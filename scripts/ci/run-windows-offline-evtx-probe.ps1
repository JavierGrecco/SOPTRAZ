# Runs native offline EVTX API and private-staging smoke tests on an ephemeral Windows runner.
# The fixture is pinned to an immutable upstream commit, verified by size and Git blob hash,
# then deleted from RUNNER_TEMP. It is never committed or uploaded as an artifact.

$ErrorActionPreference = "Stop"

if ($env:RUNNER_OS -ne "Windows") {
    throw "This EVTX API probe must run on a Windows GitHub Actions runner."
}

$fixtureUri = "https://raw.githubusercontent.com/Velocidex/evtx/d29c6e8260a64a462807f0f80bdb695501f1f7d9/testdata/Security_1_record.evtx"
$expectedSize = 69632
$expectedGitBlob = "0d5a9bf8efe2bd75b4b21f8769fc4db8ccac5f0e"
$fixturePath = Join-Path $env:RUNNER_TEMP "soptraz-probe.evtx"

try {
    Invoke-WebRequest -Uri $fixtureUri -OutFile $fixturePath -TimeoutSec 30

    $fixture = Get-Item -LiteralPath $fixturePath
    if ($fixture.Length -ne $expectedSize) {
        throw "Pinned EVTX fixture size mismatch: expected $expectedSize, got $($fixture.Length)."
    }

    $actualGitBlob = (git hash-object -- $fixturePath).Trim().ToLowerInvariant()
    if ($LASTEXITCODE -ne 0) {
        throw "Git could not hash the downloaded EVTX fixture."
    }
    if ($actualGitBlob -ne $expectedGitBlob) {
        throw "Pinned EVTX fixture Git blob mismatch: $actualGitBlob."
    }

    $env:SOPTRAZ_TEST_EVTX_FIXTURE = $fixturePath
    go test -v -count=1 -run '^(TestWindowsEVTXProbeOptionalWinPEFixtureSmoke|TestWindowsOfflineEVTXStagingAndQuerySmoke|TestWindowsEVTXStagingVolumeGUIDExtraction|TestWindowsEVTXStagingRefusesSelectedSourceVolume)$' ./internal/modules/windowsoffline
    if ($LASTEXITCODE -ne 0) {
        throw "Native Windows offline EVTX staging/API smoke tests failed with exit code $LASTEXITCODE."
    }
}
finally {
    Remove-Item -LiteralPath $fixturePath -Force -ErrorAction SilentlyContinue
    Remove-Item Env:SOPTRAZ_TEST_EVTX_FIXTURE -ErrorAction SilentlyContinue
}
