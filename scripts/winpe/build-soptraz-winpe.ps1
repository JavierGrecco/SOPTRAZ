[CmdletBinding()]
param(
    [ValidateSet("amd64", "arm64")]
    [string]$Architecture = "amd64",
    [Parameter(Mandatory = $true)]
    [string]$SoptrazExe,
    [Parameter(Mandatory = $true)]
    [ValidatePattern("^[A-Fa-f0-9]{64}$")]
    [string]$ExpectedSha256,
    [Parameter(Mandatory = $true)]
    [string]$WorkDirectory,
    [Parameter(Mandatory = $true)]
    [string]$OutputIso
)

$ErrorActionPreference = "Stop"
$mounted = $false
$mountDirectory = $null
$dism = $null

function Assert-File([string]$Path, [string]$Description) {
    if (-not (Test-Path -LiteralPath $Path -PathType Leaf)) {
        throw "$Description was not found: $Path"
    }
    $item = Get-Item -LiteralPath $Path -Force
    if (($item.Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0) {
        throw "$Description must not be a reparse point: $Path"
    }
}

function Get-PeMachine([string]$Path) {
    $stream = [IO.File]::Open($Path, [IO.FileMode]::Open, [IO.FileAccess]::Read, [IO.FileShare]::Read)
    try {
        $reader = New-Object IO.BinaryReader($stream)
        if ($reader.ReadUInt16() -ne 0x5A4D) {
            throw "SOPTRAZ executable does not have a valid DOS header."
        }
        $stream.Position = 0x3C
        $peOffset = $reader.ReadUInt32()
        if ($peOffset -gt ($stream.Length - 6)) {
            throw "SOPTRAZ executable has an invalid PE header offset."
        }
        $stream.Position = $peOffset
        if ($reader.ReadUInt32() -ne 0x00004550) {
            throw "SOPTRAZ executable does not have a valid PE signature."
        }
        return $reader.ReadUInt16()
    }
    finally {
        $stream.Dispose()
    }
}

function Invoke-AdkCmdScript([string]$EnvironmentScript, [string]$ScriptPath, [string]$Arguments) {
    # DandISetEnv.bat configures ADK tool paths for this cmd.exe process.
    # Run the requested command in the same process to retain that environment.
    $commandLine = 'call "' + $EnvironmentScript + '" && call "' + $ScriptPath + '" ' + $Arguments
    & $env:ComSpec /d /s /c ('"' + $commandLine + '"')
    if ($LASTEXITCODE -ne 0) {
        throw "ADK command failed with exit code $LASTEXITCODE: $ScriptPath"
    }
}

try {
    if (-not $IsWindows -and $env:OS -ne "Windows_NT") {
        throw "This script must run on Windows with the Windows ADK installed."
    }

    $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
    $principal = New-Object Security.Principal.WindowsPrincipal($identity)
    if (-not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
        throw "Run this script from an elevated PowerShell session."
    }

    if (-not [IO.Path]::IsPathRooted($SoptrazExe) -or
        -not [IO.Path]::IsPathRooted($WorkDirectory) -or
        -not [IO.Path]::IsPathRooted($OutputIso)) {
        throw "SoptrazExe, WorkDirectory and OutputIso must be absolute paths."
    }

    Assert-File -Path $SoptrazExe -Description "SOPTRAZ executable"
    $actualHash = (Get-FileHash -LiteralPath $SoptrazExe -Algorithm SHA256).Hash
    if ($actualHash -ne $ExpectedSha256.ToUpperInvariant()) {
        throw "SOPTRAZ executable SHA-256 does not match ExpectedSha256."
    }

    $machine = Get-PeMachine -Path $SoptrazExe
    $expectedMachine = if ($Architecture -eq "amd64") { 0x8664 } else { 0xAA64 }
    if ($machine -ne $expectedMachine) {
        throw ("SOPTRAZ executable architecture does not match {0}. PE machine: 0x{1:X4}" -f $Architecture, $machine)
    }

    if (Test-Path -LiteralPath $WorkDirectory) {
        throw "WorkDirectory already exists. Use a new empty path; this script never deletes an existing work directory."
    }
    if (Test-Path -LiteralPath $OutputIso) {
        throw "OutputIso already exists. Choose a new output path; existing files are never overwritten."
    }
    $outputParent = Split-Path -Parent $OutputIso
    if (-not (Test-Path -LiteralPath $outputParent -PathType Container)) {
        throw "Output directory does not exist: $outputParent"
    }

    $rootsKey = "HKLM:\SOFTWARE\Microsoft\Windows Kits\Installed Roots"
    $roots = Get-ItemProperty -LiteralPath $rootsKey -Name KitsRoot10 -ErrorAction Stop
    $kitsRoot = [string]$roots.KitsRoot10
    if ([string]::IsNullOrWhiteSpace($kitsRoot)) {
        throw "Windows Kits registry value KitsRoot10 is empty."
    }

    $adkRoot = Join-Path $kitsRoot "Assessment and Deployment Kit"
    $deploymentTools = Join-Path $adkRoot "Deployment Tools"
    $winPERoot = Join-Path $adkRoot "Windows Preinstallation Environment"
    $copype = Join-Path $winPERoot "copype.cmd"
    $makeMedia = Join-Path $winPERoot "MakeWinPEMedia.cmd"
    $hostArch = $env:PROCESSOR_ARCHITEW6432
    if ([string]::IsNullOrWhiteSpace($hostArch)) {
        $hostArch = $env:PROCESSOR_ARCHITECTURE
    }
    $hostToolsArch = if ($hostArch -eq "ARM64") { "arm64" } elseif ($hostArch -eq "AMD64") { "amd64" } else { "x86" }
    $ocPath = Join-Path (Join-Path $deploymentTools ($hostToolsArch + "\Oscdimg")) "oscdimg.exe"
    $hostDismPath = Join-Path (Join-Path $deploymentTools ($hostToolsArch + "\DISM")) "dism.exe"
    $targetOCs = Join-Path (Join-Path $winPERoot $Architecture) "WinPE_OCs"

    $adkEnvironment = Join-Path $deploymentTools "DandISetEnv.bat"
    Assert-File -Path $adkEnvironment -Description "ADK Deployment Tools environment script"
    Assert-File -Path $copype -Description "WinPE copype.cmd"
    Assert-File -Path $makeMedia -Description "WinPE MakeWinPEMedia.cmd"
    Assert-File -Path $ocPath -Description "ADK oscdimg.exe"
    Assert-File -Path $hostDismPath -Description "ADK DISM executable"
    if (-not (Test-Path -LiteralPath $targetOCs -PathType Container)) {
        throw "WinPE optional-component directory for $Architecture was not found: $targetOCs"
    }

    $dism = $hostDismPath
    $mountDirectory = Join-Path $WorkDirectory "mount"

    Write-Host "SOPTRAZ WinPE ISO builder"
    Write-Host "Target architecture: $Architecture"
    Write-Host "ADK root: $adkRoot"
    Write-Host "WinPE add-on: $winPERoot"
    Write-Host "SOPTRAZ SHA-256: $actualHash"
    Write-Host "This build creates a local ISO only. It does not write to USB or modify physical disks."

    Invoke-AdkCmdScript -EnvironmentScript $adkEnvironment -ScriptPath $copype -Arguments ($Architecture + ' "' + $WorkDirectory + '"')

    $bootWim = Join-Path (Join-Path $WorkDirectory "media") "sources\boot.wim"
    Assert-File -Path $bootWim -Description "WinPE boot.wim"

    if (Test-Path -LiteralPath $mountDirectory) {
        $mountItem = Get-Item -LiteralPath $mountDirectory -Force
        if (($mountItem.Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0 -or
            -not $mountItem.PSIsContainer -or
            (Get-ChildItem -LiteralPath $mountDirectory -Force | Select-Object -First 1)) {
            throw "The WinPE mount directory must be a real, empty directory."
        }
    }
    else {
        New-Item -ItemType Directory -Path $mountDirectory | Out-Null
    }

    & $dism /Mount-Image "/ImageFile:$bootWim" /Index:1 "/MountDir:$mountDirectory"
    if ($LASTEXITCODE -ne 0) {
        throw "DISM failed to mount boot.wim with exit code $LASTEXITCODE."
    }
    $mounted = $true

    $soptrazDirectory = Join-Path $mountDirectory "SOPTRAZ"
    New-Item -ItemType Directory -Path $soptrazDirectory -Force | Out-Null
    Copy-Item -LiteralPath $SoptrazExe -Destination (Join-Path $soptrazDirectory "soptraz.exe")

    $startnetSource = Join-Path $PSScriptRoot "Startnet.cmd"
    Assert-File -Path $startnetSource -Description "SOPTRAZ Startnet.cmd"
    $startnetDestination = Join-Path $mountDirectory "Windows\System32\startnet.cmd"
    Copy-Item -LiteralPath $startnetSource -Destination $startnetDestination -Force

    $copiedHash = (Get-FileHash -LiteralPath (Join-Path $soptrazDirectory "soptraz.exe") -Algorithm SHA256).Hash
    if ($copiedHash -ne $ExpectedSha256.ToUpperInvariant()) {
        throw "SOPTRAZ executable hash changed during image customization."
    }

    & $dism /Unmount-Image "/MountDir:$mountDirectory" /Commit
    if ($LASTEXITCODE -ne 0) {
        throw "DISM failed to commit the customized boot image with exit code $LASTEXITCODE."
    }
    $mounted = $false

    Invoke-AdkCmdScript -EnvironmentScript $adkEnvironment -ScriptPath $makeMedia -Arguments ('/ISO "' + $WorkDirectory + '" "' + $OutputIso + '"')
    Assert-File -Path $OutputIso -Description "Generated SOPTRAZ WinPE ISO"
    $isoHash = (Get-FileHash -LiteralPath $OutputIso -Algorithm SHA256).Hash

    Write-Host ""
    Write-Host "ISO generated successfully:"
    Write-Host "  $OutputIso"
    Write-Host "  SHA-256: $isoHash"
    Write-Host ""
    Write-Host "Next: test this ISO in a disposable VM with UEFI and Secure Boot settings before using it on a customer PC."
    Write-Host "No USB device was formatted or written."
}
catch {
    if ($mounted -and $mountDirectory -and $dism) {
        & $dism /Unmount-Image "/MountDir:$mountDirectory" /Discard | Out-Host
    }
    Write-Error $_
    exit 1
}
