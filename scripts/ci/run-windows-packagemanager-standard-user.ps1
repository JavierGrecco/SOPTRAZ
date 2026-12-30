$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

$workspace = $env:GITHUB_WORKSPACE
$resultsDirectory = Join-Path $env:RUNNER_TEMP "soptraz-packagemanager-standard-user"
$csharpDirectory = Join-Path $workspace "tests\windows-packagemanager-probe\bin\Release\net10.0-windows10.0.19041.0"
$csharpExecutable = Join-Path $csharpDirectory "WindowsPackageProbe.exe"
$goBuiltExecutable = Join-Path $env:RUNNER_TEMP "soptraz-packagemanager-go.exe"
$goExecutable = Join-Path $resultsDirectory "soptraz-packagemanager-go.exe"
$csharpOutput = Join-Path $resultsDirectory "soptraz-packagemanager-csharp-standard-user.json"
$goOutput = Join-Path $resultsDirectory "soptraz-packagemanager-go-standard-user.json"
$csharpError = Join-Path $resultsDirectory "soptraz-packagemanager-csharp-standard-user.stderr.txt"
$goError = Join-Path $resultsDirectory "soptraz-packagemanager-go-standard-user.stderr.txt"

foreach ($requiredPath in @($csharpExecutable, $goBuiltExecutable)) {
    if (-not (Test-Path -LiteralPath $requiredPath -PathType Leaf)) {
        throw "No existe el ejecutable esperado para la prueba estándar: $requiredPath"
    }
}

New-Item -ItemType Directory -Path $resultsDirectory -Force | Out-Null
Copy-Item -LiteralPath $goBuiltExecutable -Destination $goExecutable -Force

$randomBytes = [System.Security.Cryptography.RandomNumberGenerator]::GetBytes(32)
$passwordText = [Convert]::ToBase64String($randomBytes) + "Aa1!"
[Array]::Clear($randomBytes, 0, $randomBytes.Length)
$securePassword = ConvertTo-SecureString -String $passwordText -AsPlainText -Force
$passwordText = $null
$userName = "soptrazci" + [Guid]::NewGuid().ToString("N").Substring(0, 8)
$userCreated = $false
$icacls = Join-Path $env:SystemRoot "System32\icacls.exe"

try {
    New-LocalUser -Name $userName -Password $securePassword -AccountNeverExpires -PasswordNeverExpires -UserMayNotChangePassword -Description "SOPTRAZ standard-user probe" | Out-Null
    $userCreated = $true

    $usersGroup = Get-LocalGroup -SID "S-1-5-32-545"
    $createdUser = Get-LocalUser -Name $userName
    $alreadyInUsers = Get-LocalGroupMember -Group $usersGroup.Name |
        Where-Object { $_.SID -and $_.SID.Value -eq $createdUser.SID.Value }
    if (-not $alreadyInUsers) {
        Add-LocalGroupMember -Group $usersGroup.Name -Member $userName
    }

    $principal = "$env:COMPUTERNAME\$userName"
    & $icacls $resultsDirectory /grant ("{0}:(OI)(CI)M" -f $principal) /T /C | Out-Null
    if ($LASTEXITCODE -ne 0) {
        throw "No se pudieron asignar permisos temporales al directorio de resultados."
    }
    & $icacls $csharpDirectory /grant ("{0}:(OI)(CI)RX" -f $principal) /T /C | Out-Null
    if ($LASTEXITCODE -ne 0) {
        throw "No se pudo conceder lectura/ejecución del probe C# al usuario estándar."
    }

    $credential = [System.Management.Automation.PSCredential]::new($principal, $securePassword)

    $csharpProcess = Start-Process -FilePath $csharpExecutable -Credential $credential -LoadUserProfile -WorkingDirectory $csharpDirectory -PassThru -Wait -RedirectStandardOutput $csharpOutput -RedirectStandardError $csharpError
    if ($csharpProcess.ExitCode -ne 0) {
        $details = if (Test-Path -LiteralPath $csharpError) { Get-Content -LiteralPath $csharpError -Raw } else { "sin stderr" }
        throw "El probe C# bajo usuario estándar terminó con código $($csharpProcess.ExitCode): $details"
    }

    $goProcess = Start-Process -FilePath $goExecutable -Credential $credential -LoadUserProfile -WorkingDirectory $resultsDirectory -PassThru -Wait -RedirectStandardOutput $goOutput -RedirectStandardError $goError
    if ($goProcess.ExitCode -ne 0) {
        $details = if (Test-Path -LiteralPath $goError) { Get-Content -LiteralPath $goError -Raw } else { "sin stderr" }
        throw "El probe Go bajo usuario estándar terminó con código $($goProcess.ExitCode): $details"
    }

    $csharpReport = Get-Content -LiteralPath $csharpOutput -Raw | ConvertFrom-Json
    $goReport = Get-Content -LiteralPath $goOutput -Raw | ConvertFrom-Json
    if ($csharpReport.process_package_identity -ne "absent") {
        throw "El probe estándar C# no confirmó ausencia de Package Identity."
    }
    if ($csharpReport.process_token_elevation -ne "not_elevated") {
        throw "El proceso creado para el usuario estándar no informa un token no elevado."
    }
    if ($csharpReport.mutations_applied -ne $false -or $goReport.mutations_applied -ne $false) {
        throw "Un probe informó posibles mutaciones; se rechaza el resultado."
    }
    if ($goReport.architecture -ne "amd64") {
        throw "El probe Go no confirmó la arquitectura AMD64 esperada."
    }

    $summary = [ordered]@{
        execution_context = "standard_user"
        process_token_elevation = $csharpReport.process_token_elevation
        csharp_queries = @($csharpReport.queries | Select-Object query, status, package_count, truncated)
        go_queries = @($goReport.queries | Select-Object query, status, package_count, truncated)
        mutations_applied = $false
    }
    $summary | ConvertTo-Json -Depth 5 | Write-Output
}
finally {
    if ($userCreated) {
        Remove-LocalUser -Name $userName -ErrorAction Stop
        $remainingUser = Get-LocalUser -Name $userName -ErrorAction SilentlyContinue
        if ($null -ne $remainingUser) {
            throw "La cuenta temporal de prueba no se eliminó correctamente."
        }
    }
    if ($null -ne $securePassword) {
        $securePassword.Dispose()
    }
}