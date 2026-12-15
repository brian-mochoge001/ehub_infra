<#
.SYNOPSIS
    Deploy the eHub schema and database ownership contracts to a Neon Postgres database.

.DESCRIPTION
    Applies the same SQL, in the same order, that the local compose bootstrap uses:

        01  services/eHubGo/schema.sql
        02  services/eHubGo/migrations/001_ecommerce_filtering.sql
        03  services/wallet-service/migrations/001_wallet.sql
        04  services/marketplace-c2c/migrations/001_c2c_listing_policies.sql
        05  services/dispatch-service/migrations/002_ride_lifecycle.sql
        06  services/dispatch-service/migrations/003_vehicle_tiers.sql
        07  services/dispatch-service/migrations/004_delivery_lifecycle.sql
        08  services/dispatch-service/migrations/005_delivery_fare_and_readiness.sql
        09  services/dispatch-service/migrations/006_delivery_offers.sql
        10  services/dispatch-service/migrations/007_delivery_proofs.sql
        11  services/dispatch-service/migrations/008_service_ratings.sql
        12  services/dispatch-service/migrations/009_ride_hardening.sql
        13  services/estay-service/migrations/001_estay.sql
        13b services/estay-service/migrations/002_host_merchant.sql
        13c services/estay-service/migrations/003_estay_payments.sql
        14  services/marketplace-b2b/migrations/001_catalog_taxonomy_and_promotions.sql
        15  services/merchant-service/migrations/001_merchant.sql
        15b services/merchant-service/migrations/002_capability_review.sql
        15c services/merchant-service/migrations/003_document_review.sql
        15d services/merchant-service/migrations/004_staff_rbac.sql
        15e services/cinema-service/migrations/001_cinema.sql
        15e1 services/cinema-service/migrations/002_row_seat_counts.sql
        15e2 services/cinema-service/migrations/003_cinema_payments.sql
        15f services/identity-service/migrations/001_identity.sql
        15f1 services/travel-service/migrations/001_travel.sql
        15f2 services/travel-service/migrations/002_travel_payments.sql
        15g services/liquor-service/migrations/001_liquor.sql
        16  infra/db/contracts.sql                      (roles + least-privilege grants)

    and then runs infra/db/verify_contracts.sql as the deploy gate. Every file is
    applied with ON_ERROR_STOP, so the first failure aborts the run.

    The script needs a psql client. It uses one already on PATH if present,
    otherwise a throwaway container built from the same PostGIS image the local
    stack uses - so it works without installing anything, and without the local
    stack running (except for -LoadReferenceData, which reads from it).

.PARAMETER NeonUrl
    Neon connection string, using the DIRECT endpoint (not the "-pooler" host,
    which is PgBouncer and is not appropriate for DDL). For example:

        postgresql://neondb_owner:PASSWORD@ep-xxxx.us-east-2.aws.neon.tech/neondb?sslmode=require

.PARAMETER LoadReferenceData
    Also copy the reference tables below from the local ehub_db. Requires the
    local ehub_postgres container to be running. Tables are copied in the order
    given; a self-referencing table (categories.parent_id) therefore needs its
    rows to arrive parent-first, and pg_dump warns when the source has circular
    foreign keys. Deeper trees may need a manual load.

.PARAMETER ReferenceTables
    Tables copied by -LoadReferenceData, in foreign-key order.
    Default: categories, brands, product_models.
    `vehicle_types` is deliberately not copied by default: the schema files seed
    the bookable tiers and add the class/cargo/services columns, so copying the
    local rows would push development fixtures over the deployed catalogue. Pass
    it explicitly to copy it anyway - the copy uses ON CONFLICT DO NOTHING, so a
    tier that already exists is left alone.

.PARAMETER SkipVerify
    Skip the ownership-contract verification step. Not recommended.

.PARAMETER AllowLocal
    Permit a target that looks local (localhost / 127.0.0.1 / the compose host).
    Off by default so a mistyped URL cannot re-deploy over the local database.

.EXAMPLE
    ./push_to_neon.ps1 -NeonUrl $env:NEON_DATABASE_URL

.EXAMPLE
    ./push_to_neon.ps1 -NeonUrl $env:NEON_DATABASE_URL -LoadReferenceData

.NOTES
    contracts.sql installs roles with development passwords (ehub-dev-<service>).
    Rotate them in Neon before exposing the database, and keep production
    credentials out of the repository.
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [string]$NeonUrl,

    [string]$RepoRoot = '',

    [switch]$LoadReferenceData,
    [string[]]$ReferenceTables = @('categories', 'brands', 'product_models'),

    [switch]$SkipVerify,
    [switch]$AllowLocal
)

$ErrorActionPreference = 'Stop'

if (-not $RepoRoot) {
    $RepoRoot = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
}

# Shared by the local compose bootstrap and this script; keep them in step.
$SchemaFiles = @(
    'services/eHubGo/schema.sql',
    'services/eHubGo/migrations/001_ecommerce_filtering.sql',
    'services/wallet-service/migrations/001_wallet.sql',
    'services/marketplace-c2c/migrations/001_c2c_listing_policies.sql',
    'services/dispatch-service/migrations/002_ride_lifecycle.sql',
    'services/dispatch-service/migrations/003_vehicle_tiers.sql',
    'services/dispatch-service/migrations/004_delivery_lifecycle.sql',
    'services/dispatch-service/migrations/005_delivery_fare_and_readiness.sql',
    'services/dispatch-service/migrations/006_delivery_offers.sql',
    'services/dispatch-service/migrations/007_delivery_proofs.sql',
    'services/dispatch-service/migrations/008_service_ratings.sql',
    'services/dispatch-service/migrations/009_ride_hardening.sql',
    'services/dispatch-service/migrations/010_external_liquor_orders.sql',
    'services/dispatch-service/migrations/011_recipient_id_proof.sql',
    'services/estay-service/migrations/001_estay.sql',
    'services/estay-service/migrations/002_host_merchant.sql',
    'services/estay-service/migrations/003_estay_payments.sql',
    'services/marketplace-b2b/migrations/001_catalog_taxonomy_and_promotions.sql',
    'services/merchant-service/migrations/001_merchant.sql',
    'services/merchant-service/migrations/002_capability_review.sql',
    'services/merchant-service/migrations/003_document_review.sql',
    'services/merchant-service/migrations/004_staff_rbac.sql',
    'services/cinema-service/migrations/001_cinema.sql',
    'services/cinema-service/migrations/002_row_seat_counts.sql',
    'services/cinema-service/migrations/003_cinema_payments.sql',
    'services/identity-service/migrations/001_identity.sql',
    'services/travel-service/migrations/001_travel.sql',
    'services/travel-service/migrations/002_travel_payments.sql',
    'services/liquor-service/migrations/001_liquor.sql',
    'services/liquor-service/migrations/002_liquor_payments.sql',
    'services/liquor-service/migrations/003_liquor_dispatch.sql',
    'services/food-service/migrations/001_food.sql',
    'services/food-service/migrations/002_food_orders.sql',
    'services/grocery-service/migrations/001_grocery.sql',
    'services/grocery-service/migrations/002_grocery_orders.sql',
    'infra/db/contracts.sql'
)
$VerifyFile = 'infra/db/verify_contracts.sql'

# ---------------------------------------------------------------------------
# Helpers
# ---------------------------------------------------------------------------

function Get-MaskedUrl([string]$Url) {
    return ($Url -replace '://[^@/]*@', '://***@')
}

function New-PsqlRunner {
    $local = Get-Command psql -ErrorAction SilentlyContinue
    if ($local) {
        return @{ Kind = 'local'; Description = "local psql ($($local.Source))" }
    }

    $docker = Get-Command docker -ErrorAction SilentlyContinue
    if (-not $docker) {
        throw "No psql client found and docker is unavailable. Install psql, or start Docker and retry."
    }

    $image = 'postgis/postgis:15-3.4-alpine'
    return @{
        Kind        = 'docker'
        Image       = $image
        Repo        = $RepoRoot
        Description = "throwaway container $image"
    }
}

function Invoke-PsqlFile {
    param($Runner, [string]$Url, [string]$RelativePath)

    $full = Join-Path $RepoRoot $RelativePath
    if (-not (Test-Path $full)) {
        throw "Missing SQL file: $RelativePath"
    }

    # psql reports NOTICE/WARNING on stderr, and Windows PowerShell promotes a
    # native command's stderr to a terminating error while
    # $ErrorActionPreference is 'Stop'. Relax it for the call and let the exit
    # code decide, otherwise an idempotent "does not exist, skipping" aborts a
    # perfectly good deploy. The assignment is scoped to this function.
    $ErrorActionPreference = 'Continue'

    Write-Host "  -> $RelativePath" -ForegroundColor DarkGray
    if ($Runner.Kind -eq 'local') {
        & psql $Url -v ON_ERROR_STOP=1 -q -f $full
    }
    else {
        $inContainer = '/sql/' + ($RelativePath -replace '\\', '/')
        docker run --rm -v "${RepoRoot}:/sql:ro" $Runner.Image psql $Url -v ON_ERROR_STOP=1 -q -f $inContainer
    }
    if ($LASTEXITCODE -ne 0) {
        throw "psql failed applying $RelativePath (exit $LASTEXITCODE)"
    }
}

function Invoke-PsqlText {
    param($Runner, [string]$Url, [string]$Sql)

    $ErrorActionPreference = 'Continue'

    if ($Runner.Kind -eq 'local') {
        $output = & psql $Url -v ON_ERROR_STOP=1 -t -A -c $Sql
    }
    else {
        $output = docker run --rm $Runner.Image psql $Url -v ON_ERROR_STOP=1 -t -A -c $Sql
    }
    if ($LASTEXITCODE -ne 0) {
        throw "psql query failed: $Sql"
    }
    return ($output | Where-Object { $_ -ne '' })
}

function Copy-ReferenceData {
    param([string]$Url, [string[]]$Tables)

    $ErrorActionPreference = 'Continue'

    $state = docker inspect -f '{{.State.Running}}' ehub_postgres
    if ($LASTEXITCODE -ne 0 -or ($state | Select-Object -First 1) -ne 'true') {
        throw "-LoadReferenceData reads from the local database, but the 'ehub_postgres' container is not running."
    }

    $tableArgs = ($Tables | ForEach-Object { "-t $_" }) -join ' '
    # ON CONFLICT DO NOTHING keeps a repeat run from colliding with rows the
    # schema files already seeded (vehicle_types in particular).
    # Single-quoted here so $NEON_URL reaches the container's shell unexpanded.
    $shell = 'pg_dump -U user -d ehub_db --data-only --no-owner --column-inserts --on-conflict-do-nothing ' + $tableArgs + ' | psql "$NEON_URL" -v ON_ERROR_STOP=1'
    Write-Host "  -> $($Tables -join ', ')" -ForegroundColor DarkGray
    docker exec -e "NEON_URL=$Url" ehub_postgres sh -c $shell
    if ($LASTEXITCODE -ne 0) {
        throw "loading reference data failed (does every table in -ReferenceTables exist locally?)"
    }
}

# ---------------------------------------------------------------------------
# Guard rails
# ---------------------------------------------------------------------------

if ($NeonUrl -notmatch '^(postgres|postgresql)://') {
    throw "NeonUrl must be a postgres:// or postgresql:// connection string."
}

if (-not $AllowLocal -and $NeonUrl -match '(?i)(localhost|127\.0\.0\.1|@postgres[:/])') {
    throw "Refusing to deploy: the target looks like a local database. Pass -AllowLocal if that is really intended."
}

if ($NeonUrl -notmatch '(?i)sslmode=') {
    Write-Warning "The connection string has no sslmode. Neon requires TLS; add ?sslmode=require."
}

$runner = New-PsqlRunner

Write-Host ""
Write-Host "eHub -> Neon" -ForegroundColor Cyan
Write-Host "  target : $(Get-MaskedUrl $NeonUrl)"
Write-Host "  client : $($runner.Description)"
Write-Host ""

# ---------------------------------------------------------------------------
# Preflight
# ---------------------------------------------------------------------------

$server = Invoke-PsqlText $runner $NeonUrl 'select version();'
$who = Invoke-PsqlText $runner $NeonUrl 'select current_database() || '' as '' || current_user;'
Write-Host "  server : $(($server | Select-Object -First 1))"
Write-Host "  as     : $($who | Select-Object -First 1)"

$postgis = Invoke-PsqlText $runner $NeonUrl "select coalesce(installed_version, default_version || ' (available)') from pg_available_extensions where name = 'postgis';"
if (-not $postgis) {
    throw "PostGIS is not available on this database. Enable the postgis extension for the Neon project, then retry (schema.sql declares GEOGRAPHY columns)."
}
Write-Host "  postgis: $($postgis | Select-Object -First 1)"
Write-Host ""

# ---------------------------------------------------------------------------
# Schema, then the contract
# ---------------------------------------------------------------------------

Write-Host "Applying schema (order matches the local bootstrap)" -ForegroundColor Cyan
foreach ($file in $SchemaFiles) {
    Invoke-PsqlFile $runner $NeonUrl $file
}

if ($LoadReferenceData) {
    Write-Host ""
    Write-Host "Loading reference data" -ForegroundColor Cyan
    Copy-ReferenceData -Url $NeonUrl -Tables $ReferenceTables
}

# ---------------------------------------------------------------------------
# Gate
# ---------------------------------------------------------------------------

if (-not $SkipVerify) {
    Write-Host ""
    Write-Host "Verifying ownership contracts" -ForegroundColor Cyan
    Invoke-PsqlFile $runner $NeonUrl $VerifyFile
}

Write-Host ""
Write-Host "Done." -ForegroundColor Green
Write-Host @"

Next: point each service at Neon using its own role (see infra/db/OWNERSHIP.md),
for example on the pooled endpoint:

  ehub_auth        postgresql://ehub_auth:PASSWORD@<host>-pooler.../neondb?sslmode=require
  ehub_wallet      postgresql://ehub_wallet:PASSWORD@<host>-pooler.../neondb?sslmode=require
  ehub_dispatch    postgresql://ehub_dispatch:PASSWORD@<host>-pooler.../neondb?sslmode=require
  ehub_fulfillment postgresql://ehub_fulfillment:PASSWORD@<host>-pooler.../neondb?sslmode=require
  ehub_b2b         postgresql://ehub_b2b:PASSWORD@<host>-pooler.../neondb?sslmode=require
  ehub_c2c         postgresql://ehub_c2c:PASSWORD@<host>-pooler.../neondb?sslmode=require
  ehub_estay       postgresql://ehub_estay:PASSWORD@<host>-pooler.../neondb?sslmode=require
  ehub_merchant    postgresql://ehub_merchant:PASSWORD@<host>-pooler.../neondb?sslmode=require

The roles currently carry the development passwords from contracts.sql
(ehub-dev-<service>). Rotate them before exposing this database.
"@
