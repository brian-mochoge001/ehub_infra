# Builds an OSRM MLD graph for Kenya. OSRM needs a preprocessed .osrm graph;
# unlike Photon it cannot import a raw PBF at serve time.
#
# Run once from the repository root:
#   powershell -NoProfile -ExecutionPolicy Bypass -File infra/geo/prepare-osrm.ps1
#
# The resulting files live in infra/geo/osrm-data and are mounted read-only by
# the `osrm` service in infra/docker-compose.geo.yml.
[CmdletBinding()]
param(
    [string]$Region = 'kenya',
    [string]$PbfUrl = 'https://download.geofabrik.de/africa/kenya-latest.osm.pbf',
    [string]$Image = 'osrm/osrm-backend:v5.25.0',
    [int]$Threads = 2
)

$ErrorActionPreference = 'Stop'

$root = Split-Path -Parent $MyInvocation.MyCommand.Path
$dataDir = Join-Path $root 'osrm-data'
New-Item -ItemType Directory -Force -Path $dataDir | Out-Null
$dataDir = (Resolve-Path $dataDir).Path

$pbf = Join-Path $dataDir "$Region-latest.osm.pbf"
$graph = Join-Path $dataDir "$Region-latest.osrm"

if (-not (Test-Path $pbf)) {
    Write-Host "Downloading $PbfUrl"
    $partial = "$pbf.part"
    if (Test-Path $partial) { Remove-Item -Force $partial }
    & curl.exe -fL --retry 3 --retry-delay 2 -o $partial $PbfUrl
    if ($LASTEXITCODE -ne 0) { throw "Download failed with exit code $LASTEXITCODE" }
    Move-Item -Force $partial $pbf
}

if (-not (Test-Path $graph)) {
    Write-Host 'Extracting the OSRM graph (this can take several minutes)...'
    & docker run --rm -t -v "${dataDir}:/data" $Image `
        osrm-extract --threads $Threads -p /opt/car.lua "/data/$Region-latest.osm.pbf"
    if ($LASTEXITCODE -ne 0) { throw "osrm-extract failed with exit code $LASTEXITCODE" }

    Write-Host 'Partitioning the OSRM graph...'
    & docker run --rm -t -v "${dataDir}:/data" $Image `
        osrm-partition --threads $Threads "/data/$Region-latest.osrm"
    if ($LASTEXITCODE -ne 0) { throw "osrm-partition failed with exit code $LASTEXITCODE" }

    Write-Host 'Customizing the OSRM graph...'
    & docker run --rm -t -v "${dataDir}:/data" $Image `
        osrm-customize --threads $Threads "/data/$Region-latest.osrm"
    if ($LASTEXITCODE -ne 0) { throw "osrm-customize failed with exit code $LASTEXITCODE" }
}

Write-Host "OSRM graph ready: $graph"
