# Runs the native EvtQueryFilePath smoke test with a pinned, single-record EVTX fixture.
# The fixture is downloaded only to the ephemeral CI runner, hash-checked, and deleted.
# Upstream: Velocidex/evtx at d29c6e8260a64a462807f0f80bdb695501f1f7d9
# Upstream Git blob: 0d5a9bf8efe2bd75b4b21f8769fc4db8ccac5f0e
# SHA-256: 4b4ee9fbbf33f8a67516f03b67cb6d888da574d66aa2120d6caf44223d15cfd7

$ErrorActionPreference = "Stop"

if ($env:RUNNER_OS -ne "Windows") {
    throw "This EVTX API probe must run on a Windows GitHub Actions runner."
}

$fixtureUri = "https://raw.githubusercontent.com/Velocidex/evtx/d29c6e8260a64a462807f0f80bdb695501f1f7d9/testdata/Security_1_record.evtx"
$expectedSha256 = "4b4ee9fbbf33f8a67516f03b67cb6d888da574d66aa2120d6caf44223d15cfd7"
$expectedSize = 69632
$fixturePath = Join-Path $env:RUNNER_TEMP "soptraz-probe.evtx"

try {
    Invoke-WebRequest -Uri $fixtureUri -OutFile $fixturePath -TimeoutSec 30

    $fixture = Get-Item -LiteralPath $fixturePath
    if ($fixture.Length -ne $expectedSize) {
        throw "Pinned EVTX fixture size mismatch: expected $expectedSize, got $($fixture.Length)."
    }

    $actualSha256 = (Get-FileHash -LiteralPath $fixturePath -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($actualSha256 -ne $expectedSha256) {
        throw "Pinned EVTX fixture SHA-256 mismatch: $actualSha256."
    }

    $env:SOPTRAZ_TEST_EVTX_FIXTURE = $fixturePath
    go test -v -count=1 -run '^TestWindowsEVTXProbeOptionalWinPEFixtureSmoke$' ./internal/modules/windowsoffline
    if ($LASTEXITCODE -ne 0) {
        throw "Native Windows offline EVTX API probe failed with exit code $LASTEXITCODE."
    }
}
finally {
    Remove-Item -LiteralPath $fixturePath -Force -ErrorAction SilentlyContinue
    Remove-Item Env:SOPTRAZ_TEST_EVTX_FIXTURE -ErrorAction SilentlyContinue
}
