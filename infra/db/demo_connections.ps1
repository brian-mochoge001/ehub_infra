<#
.SYNOPSIS
    Print and optionally verify the per-service mock database connections.

.DESCRIPTION
    Demonstrates the intended deployment shape: one Postgres host/database,
    one least-privilege role per extracted service, and no database connection
    for the gateway.

    The printed URLs are safe mock values for local development. For Neon or
    another provider, supply the host/database and the rotated role passwords;
    use the direct endpoint for migrations.

.PARAMETER Target
    local (default) uses localhost:5432/ehub_db and the contracts.sql
    development passwords. neon switches the defaults to sslmode=require and
    requires -HostName.

.PARAMETER HostName
    Postgres host. Required for -Target neon. Use the direct endpoint for
    migrations, not the "-pooler" endpoint.

.PARAMETER Port
    Postgres port. Defaults to 5432.

.PARAMETER Database
    Database name. Defaults to ehub_db for local and neondb for neon.

.PARAMETER SslMode
    Defaults to disable for local and require for neon.

.PARAMETER Passwords
    Optional hashtable of role passwords, for example:
        @{ neondb_owner = '...'; ehub_auth = '...'; ehub_estay = '...' }
    Missing roles are shown as placeholders in neon mode.

.PARAMETER Verify
    Connect as each role and print its search_path and table privileges. Uses
    psql if installed, otherwise Docker (the ehub_postgres container locally,
    or a throwaway PostGIS container for a remote target).

.EXAMPLE
    ./infra/db/demo_connections.ps1

.EXAMPLE
    ./infra/db/demo_connections.ps1 -Verify

.EXAMPLE
    ./infra/db/demo_connections.ps1 -Target neon `
        -HostName ep-xxxx.c-3.eu-central-1.aws.neon.tech `
        -Database neondb `
        -Passwords @{ neondb_owner = '...'; ehub_auth = '...'; ehub_estay = '...' }
#>
[CmdletBinding()]
param(
    [ValidateSet('local', 'neon')]
    [string]$Target = 'local',

    [string]$HostName = '',
    [int]$Port = 0,
    [string]$Database = '',
    [string]$SslMode = '',

    [hashtable]$Passwords = @{},

    [switch]$Verify
)

$ErrorActionPreference = 'Stop'

# ---------------------------------------------------------------------------
# Defaults
# ---------------------------------------------------------------------------

if ($Target -eq 'local') {
    if (-not $HostName) { $HostName = 'localhost' }
    if (-not $Port) { $Port = 5432 }
    if (-not $Database) { $Database = 'ehub_db' }
    if (-not $SslMode) { $SslMode = 'disable' }
    $ownerPasswordFallback = 'password'
}
else {
    if (-not $HostName) {
        throw 'Target neon requires -HostName (the direct endpoint, not the -pooler endpoint).'
    }
    if (-not $Port) { $Port = 5432 }
    if (-not $Database) { $Database = 'neondb' }
    if (-not $SslMode) { $SslMode = 'require' }
    $ownerPasswordFallback = '<owner-password>'
}

$services = @(
    @{ Name = 'auth-service';        Role = 'ehub_auth';        Schema = 'public';  Probe = 'public.users';           DevPassword = 'ehub-dev-auth' }
    @{ Name = 'wallet-service';      Role = 'ehub_wallet';      Schema = 'wallet';  Probe = 'wallet.wallet_accounts'; DevPassword = 'ehub-dev-wallet' }
    @{ Name = 'dispatch-service';    Role = 'ehub_dispatch';    Schema = 'public';  Probe = 'public.orders';          DevPassword = 'ehub-dev-dispatch' }
    @{ Name = 'fulfillment-service'; Role = 'ehub_fulfillment'; Schema = 'public';  Probe = 'public.orders';          DevPassword = 'ehub-dev-fulfillment' }
    @{ Name = 'marketplace-b2b';     Role = 'ehub_b2b';         Schema = 'public';  Probe = 'public.products';        DevPassword = 'ehub-dev-b2b' }
    @{ Name = 'marketplace-c2c';     Role = 'ehub_c2c';         Schema = 'public';  Probe = 'public.c2c_listings';    DevPassword = 'ehub-dev-c2c' }
    @{ Name = 'estay-service';       Role = 'ehub_estay';       Schema = 'estay';   Probe = 'estay.listings';         DevPassword = 'ehub-dev-estay' }
    @{ Name = 'merchant-service';    Role = 'ehub_merchant';    Schema = 'public';  Probe = 'public.merchants';       DevPassword = 'ehub-dev-merchant' }
    @{ Name = 'cinema-service';      Role = 'ehub_cinema';      Schema = 'cinema';  Probe = 'cinema.showtimes';       DevPassword = 'ehub-dev-cinema' }
    @{ Name = 'travel-service';      Role = 'ehub_travel';      Schema = 'travel';  Probe = 'travel.trips';           DevPassword = 'ehub-dev-travel' }
    @{ Name = 'food-service';        Role = 'ehub_food';        Schema = 'food';    Probe = 'food.restaurants';       DevPassword = 'ehub-dev-food' }
    @{ Name = 'grocery-service';     Role = 'ehub_grocery';     Schema = 'grocery'; Probe = 'grocery.stores';         DevPassword = 'ehub-dev-grocery' }
    @{ Name = 'identity-service';    Role = 'ehub_identity';    Schema = 'identity'; Probe = 'identity.verifications'; DevPassword = 'ehub-dev-identity' }
    @{ Name = 'liquor-service';      Role = 'ehub_liquor';      Schema = 'liquor';  Probe = 'liquor.products';        DevPassword = 'ehub-dev-liquor' }
)

# ---------------------------------------------------------------------------
# URL helpers
# ---------------------------------------------------------------------------

function Get-RolePassword {
    param([string]$Role, [string]$Fallback)

    if ($Passwords -and $Passwords.ContainsKey($Role)) {
        return [string]$Passwords[$Role]
    }
    return $Fallback
}

function New-DatabaseUrl {
    param([string]$Role, [string]$Password)

    $userPart = [uri]::EscapeDataString($Role)
    if ($Password.StartsWith('<') -and $Password.EndsWith('>')) {
        $passwordPart = $Password
    }
    else {
        $passwordPart = [uri]::EscapeDataString($Password)
    }

    $authority = if ($Port -gt 0) { "${HostName}:${Port}" } else { $HostName }
    return "postgresql://${userPart}:${passwordPart}@${authority}/${Database}?sslmode=${SslMode}"
}

function Get-MaskedUrl {
    param([string]$Url)

    return ($Url -replace '://([^:]+):([^@]+)@', '://$1:***@')
}

# ---------------------------------------------------------------------------
# Print the connection set
# ---------------------------------------------------------------------------

$ownerUrl = New-DatabaseUrl -Role $(if ($Target -eq 'neon') { 'neondb_owner' } else { 'user' }) `
    -Password (Get-RolePassword -Role 'neondb_owner' -Fallback $ownerPasswordFallback)

Write-Host ''
Write-Host 'eHub mock database connections' -ForegroundColor Cyan
Write-Host "  target   : $Target"
Write-Host "  server   : ${HostName}:${Port}"
Write-Host "  database : $Database"
Write-Host ''
Write-Host 'Owner (migrations and legacy eHubGo only)' -ForegroundColor Yellow
Write-Host "  OWNER_DATABASE_URL=$(Get-MaskedUrl $ownerUrl)"
Write-Host ''
Write-Host 'Extracted services (copy each value into that service DATABASE_URL)' -ForegroundColor Green

foreach ($service in $services) {
    $password = Get-RolePassword -Role $service.Role -Fallback $(if ($Target -eq 'neon') { "<$($service.Role)-password>" } else { $service.DevPassword })
    $url = New-DatabaseUrl -Role $service.Role -Password $password
    Write-Host ("  {0,-22} {1}" -f $service.Name, (Get-MaskedUrl $url))
    Write-Host ("  {0,-22} schema={1} probe={2}" -f '', $service.Schema, $service.Probe) -ForegroundColor DarkGray
}

Write-Host ''
Write-Host 'Gateway: no DATABASE_URL.' -ForegroundColor DarkGray
Write-Host 'The owner URL is never a service runtime URL.' -ForegroundColor DarkGray

# ---------------------------------------------------------------------------
# Optional role-isolation check
# ---------------------------------------------------------------------------

function Invoke-PsqlQuery {
    param([string]$Url, [string]$Sql)

    $ErrorActionPreference = 'Continue'
    $localPsql = Get-Command psql -ErrorAction SilentlyContinue
    if ($localPsql) {
        $output = & psql $Url -v ON_ERROR_STOP=1 -t -A -c $Sql 2>&1
        return @{ ExitCode = $LASTEXITCODE; Output = ($output -join "`n") }
    }

    $docker = Get-Command docker -ErrorAction SilentlyContinue
    if (-not $docker) {
        throw 'No psql client and no Docker available. Install psql or start Docker.'
    }

    if ($Target -eq 'local') {
        $state = docker inspect -f '{{.State.Running}}' ehub_postgres 2>$null
        if ($LASTEXITCODE -ne 0 -or ($state | Select-Object -First 1) -ne 'true') {
            throw 'Local verification needs the ehub_postgres container. Start it with: docker compose -f infra/docker-compose.yml up -d postgres'
        }
        $output = & docker exec ehub_postgres psql $Url -v ON_ERROR_STOP=1 -t -A -c $Sql 2>&1
        return @{ ExitCode = $LASTEXITCODE; Output = ($output -join "`n") }
    }

    $output = & docker run --rm postgis/postgis:15-3.4-alpine psql $Url -v ON_ERROR_STOP=1 -t -A -c $Sql 2>&1
    return @{ ExitCode = $LASTEXITCODE; Output = ($output -join "`n") }
}

if ($Verify) {
    if ($Target -eq 'neon') {
        $missing = @($services | Where-Object { -not $Passwords.ContainsKey($_.Role) } | ForEach-Object { $_.Role })
        if ($missing.Count -gt 0) {
            throw "Neon verification needs rotated passwords for: $($missing -join ', '). Pass -Passwords @{ role = 'password' }."
        }
    }

    Write-Host ''
    Write-Host 'Role-isolation check' -ForegroundColor Cyan
    Write-Host 'Columns: role | search_path | users | orders | products | c2c | estay | cinema | identity | liquor | wallet'
    Write-Host ''

    $sql = @"
SELECT current_user
  || '|' || current_setting('search_path')
  || '|' || has_table_privilege(current_user, 'public.users', 'SELECT')::text
  || '|' || has_table_privilege(current_user, 'public.orders', 'SELECT')::text
  || '|' || has_table_privilege(current_user, 'public.products', 'SELECT')::text
  || '|' || has_table_privilege(current_user, 'public.c2c_listings', 'SELECT')::text
  || '|' || CASE
              WHEN has_schema_privilege(current_user, 'estay', 'USAGE')
              THEN has_table_privilege(current_user, 'estay.listings', 'SELECT')::text
              ELSE 'false'
            END
  || '|' || CASE
              WHEN has_schema_privilege(current_user, 'cinema', 'USAGE')
              THEN has_table_privilege(current_user, 'cinema.showtimes', 'SELECT')::text
              ELSE 'false'
            END
  || '|' || CASE
              WHEN has_schema_privilege(current_user, 'identity', 'USAGE')
              THEN has_table_privilege(current_user, 'identity.verifications', 'SELECT')::text
              ELSE 'false'
            END
  || '|' || CASE
              WHEN has_schema_privilege(current_user, 'liquor', 'USAGE')
              THEN has_table_privilege(current_user, 'liquor.products', 'SELECT')::text
              ELSE 'false'
            END
  || '|' || CASE
              WHEN has_schema_privilege(current_user, 'wallet', 'USAGE')
              THEN has_table_privilege(current_user, 'wallet.wallet_accounts', 'SELECT')::text
              ELSE 'false'
            END;
"@

    foreach ($service in $services) {
        $password = Get-RolePassword -Role $service.Role -Fallback $service.DevPassword
        $url = New-DatabaseUrl -Role $service.Role -Password $password
        $result = Invoke-PsqlQuery -Url $url -Sql $sql
        if ($result.ExitCode -ne 0) {
            Write-Host ("  {0,-22} FAILED: {1}" -f $service.Name, $result.Output) -ForegroundColor Red
            continue
        }
        Write-Host ("  {0,-22} {1}" -f $service.Name, $result.Output.Trim())
    }
}
