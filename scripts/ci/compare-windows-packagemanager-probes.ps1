param(
    [ValidateSet("elevated", "standard_user")]
    [string]$Context = "elevated"
)

$ErrorActionPreference = "Stop"

$suffix = if ($Context -eq "standard_user") { "-standard-user" } else { "" }
$outputDirectory = if ($Context -eq "standard_user") {
    Join-Path $env:RUNNER_TEMP "soptraz-packagemanager-standard-user"
} else {
    $env:RUNNER_TEMP
}
$csharpPath = Join-Path $outputDirectory "soptraz-packagemanager-csharp$suffix.json"
$goPath = Join-Path $outputDirectory "soptraz-packagemanager-go$suffix.json"

if (-not (Test-Path -LiteralPath $csharpPath)) {
    throw "No existe la salida del probe C#."
}
if (-not (Test-Path -LiteralPath $goPath)) {
    throw "No existe la salida del probe Go."
}

$csharp = Get-Content -LiteralPath $csharpPath -Raw | ConvertFrom-Json
$go = Get-Content -LiteralPath $goPath -Raw | ConvertFrom-Json

if ($csharp.process_package_identity -ne "absent") {
    throw "El probe C# no confirmó el contexto unpackaged."
}
if ($csharp.process_token_elevation -notin @("elevated", "not_elevated")) {
    throw "El probe C# no pudo determinar la elevación del token."
}
if ($Context -eq "standard_user" -and $csharp.process_token_elevation -ne "not_elevated") {
    throw "La prueba estándar no se ejecutó con un token no elevado."
}
if ($go.architecture -ne "amd64" -or $go.mutations_applied -ne $false) {
    throw "El probe Go informó un contexto inesperado o posibles mutaciones."
}

$queries = @(
    "current_user_all_types",
    "current_user_main_packages",
    "current_user_first_main_family_main"
)

foreach ($queryName in $queries) {
    $csharpResult = $csharp.queries |
        Where-Object { $_.query -eq $queryName } |
        Select-Object -First 1
    $goResult = $go.queries |
        Where-Object { $_.query -eq $queryName } |
        Select-Object -First 1

    if ($null -eq $csharpResult -or $null -eq $goResult) {
        throw "Falta la consulta $queryName en uno de los probes."
    }
    if ($csharpResult.status -ne $goResult.status) {
        throw "Los probes discrepan en el estado de $queryName."
    }
    if ($csharpResult.package_count -ne $goResult.package_count) {
        throw "Los probes discrepan en el conteo de $queryName."
    }
    if ([bool]$csharpResult.truncated -ne [bool]$goResult.truncated) {
        throw "Los probes discrepan en el truncamiento de $queryName."
    }
}

Write-Output "PackageManager C# y Go coinciden en estado, conteo y truncamiento (Windows AMD64; contexto: $Context)."
