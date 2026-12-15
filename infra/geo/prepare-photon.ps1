# Builds a small Nairobi Photon fixture from the Kenya JSON dump.
#
# Photon 1.3.0 uses a hard-coded 30-second bulk timeout and flushes up to
# 10,000 documents per request. The full Kenya dump is too large for that
# timeout on a small Docker Desktop VM, so local development uses a bounded
# Nairobi subset instead. Run this once before starting the geo profile:
#
#   powershell -NoProfile -ExecutionPolicy Bypass -File infra/geo/prepare-photon.ps1
[CmdletBinding()]
param(
    [string]$DumpUrl = 'https://download1.graphhopper.com/public/africa/kenia/photon-dump-kenia-1.0-latest.jsonl.zst',
    [int]$MaxDocs = 1800,
    [double]$MinLat = -1.31,
    [double]$MaxLat = -1.24,
    [double]$MinLon = 36.78,
    [double]$MaxLon = 36.88
)

$ErrorActionPreference = 'Stop'

$root = Split-Path -Parent $MyInvocation.MyCommand.Path
$dataDir = Join-Path $root 'photon\data'
New-Item -ItemType Directory -Force -Path $dataDir | Out-Null

$fullDump = Join-Path $dataDir 'kenya-photon.jsonl.zst'
$subsetJsonl = Join-Path $dataDir 'nairobi.jsonl'
$subsetDump = Join-Path $dataDir 'nairobi.jsonl.zst'

if (-not (Test-Path $fullDump)) {
    Write-Host "Downloading $DumpUrl"
    $partial = "$fullDump.part"
    if (Test-Path $partial) { Remove-Item -Force $partial }
    & curl.exe -fL --retry 3 --retry-delay 2 -o $partial $DumpUrl
    if ($LASTEXITCODE -ne 0) { throw "Download failed with exit code $LASTEXITCODE" }
    Move-Item -Force $partial $fullDump
}

if (-not (Test-Path $subsetDump)) {
    Write-Host 'Decompressing the Kenya dump...'
    & zstd -d -f -o $subsetJsonl $fullDump
    if ($LASTEXITCODE -ne 0) { throw "zstd decompression failed with exit code $LASTEXITCODE" }

    $filtered = "$subsetJsonl.filtered"
    Write-Host 'Filtering to the Nairobi bounding box...'
    & python (Join-Path $root 'filter_photon.py') `
        --input $subsetJsonl `
        --output $filtered `
        --min-lat $MinLat `
        --max-lat $MaxLat `
        --min-lon $MinLon `
        --max-lon $MaxLon `
        --max-docs $MaxDocs
    if ($LASTEXITCODE -ne 0) { throw "Photon filtering failed with exit code $LASTEXITCODE" }

    Move-Item -Force $filtered $subsetJsonl
    Write-Host 'Compressing the Nairobi fixture...'
    & zstd -19 -f -o $subsetDump $subsetJsonl
    if ($LASTEXITCODE -ne 0) { throw "zstd compression failed with exit code $LASTEXITCODE" }

    Remove-Item -Force $subsetJsonl
}

Write-Host "Photon fixture ready: $subsetDump"
