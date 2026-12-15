# Exercises the local OSRM, Photon and gateway route endpoints with the same
# Nairobi coordinates used by the mobile apps.
[CmdletBinding()]
param(
    [string]$OsrmUrl = 'http://localhost:5000',
    [string]$PhotonUrl = 'http://localhost:2322',
    [string]$GatewayUrl = 'http://localhost:9010/api/v1/gateway',
    [double]$FromLat = -1.2864,
    [double]$FromLng = 36.8172,
    [double]$ToLat = -1.2635,
    [double]$ToLng = 36.8025
)

$ErrorActionPreference = 'Stop'

function Get-Json([string]$Uri) {
    Invoke-RestMethod -Uri $Uri -Method Get -TimeoutSec 30
}

$fromLngText = $FromLng.ToString([System.Globalization.CultureInfo]::InvariantCulture)
$fromLatText = $FromLat.ToString([System.Globalization.CultureInfo]::InvariantCulture)
$toLngText = $ToLng.ToString([System.Globalization.CultureInfo]::InvariantCulture)
$toLatText = $ToLat.ToString([System.Globalization.CultureInfo]::InvariantCulture)

Write-Host '1. OSRM road route...'
$osrm = Get-Json "$OsrmUrl/route/v1/driving/$fromLngText,$fromLatText;$toLngText,${toLatText}?overview=full&geometries=polyline"
if ($osrm.code -ne 'Ok' -or -not $osrm.routes -or $osrm.routes.Count -eq 0) {
    throw "OSRM did not return a route: $($osrm.code)"
}
$osrmRoute = $osrm.routes[0]
if (-not $osrmRoute.geometry) { throw 'OSRM returned no geometry.' }
Write-Host ("   distance={0:N0} m duration={1:N0} s polyline={2} chars" -f `
    $osrmRoute.distance, $osrmRoute.duration, $osrmRoute.geometry.Length)

Write-Host '2. Photon autocomplete...'
$photon = Get-Json "$PhotonUrl/api?q=Nairobi&limit=1&lang=en"
if (-not $photon.features -or $photon.features.Count -eq 0) {
    throw 'Photon returned no features for Nairobi.'
}
$feature = $photon.features[0]
$name = $feature.properties.name
if (-not $name) { $name = $feature.properties.city }
Write-Host ("   {0} at {1},{2}" -f $name, $feature.geometry.coordinates[1], $feature.geometry.coordinates[0])

Write-Host '3. Gateway route endpoint...'
$gateway = Get-Json "$GatewayUrl/dispatch/route?from_lat=$fromLatText&from_lng=$fromLngText&to_lat=$toLatText&to_lng=$toLngText"
if (-not $gateway.route -or -not $gateway.route.polyline) {
    throw 'Gateway returned no route polyline.'
}
Write-Host ("   distance={0:N0} m duration={1:N0} s polyline={2} chars" -f `
    $gateway.route.distance_meters, $gateway.route.duration_seconds, $gateway.route.polyline.Length)

Write-Host ''
Write-Host 'Geo smoke test passed.'
