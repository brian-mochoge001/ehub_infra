# Local Geo Providers

These services are optional and are not part of the default `docker compose up`.
They let the mobile route preview and Photon autocomplete run entirely locally.

| Service | Port | Data |
|---|---|---|
| OSRM | 5000 | `infra/geo/osrm-data/kenya-latest.osrm` |
| Photon | 2322 | named Docker volume `photon_data` + `infra/geo/photon/data/nairobi.jsonl.zst` |

## 1. Build the OSRM graph

OSRM needs a preprocessed graph, so run this once (and again when you want to
refresh the map data):

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File infra/geo/prepare-osrm.ps1
```

The script downloads the Geofabrik Kenya extract and runs `osrm-extract`,
`osrm-partition` and `osrm-customize` in the OSRM container. It can take several
minutes and roughly 2 GB of disk space.

If you want a different region, pass `-Region` and `-PbfUrl`; the compose
override currently expects the graph to be named `kenya-latest.osrm`.

## 2. Build the Photon fixture

Photon 1.3.0 sends bulk requests of up to 10,000 documents with a hard-coded
30-second response timeout. The full Kenya dump is large enough to exceed that
timeout on a small Docker Desktop VM, so local development uses a bounded
Nairobi subset:

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File infra/geo/prepare-photon.ps1
```

This requires Python 3 and `zstd` on the host. The script downloads the 21 MB
Kenya JSON dump, keeps the header/country records plus 1,800 places inside the
central Nairobi bounding box, and writes
`infra/geo/photon/data/nairobi.jsonl.zst`.

If the fixture is missing, the Photon container falls back to downloading the
full Kenya dump. That fallback may fail on low-memory Docker VMs with the
30-second bulk timeout.

## 3. Start the stack

```powershell
docker compose -f infra/docker-compose.yml -f infra/docker-compose.geo.yml `
  up -d postgres redis dispatch-service gateway osrm photon
```

The override sets `PLACES_PROVIDER=photon`, `PHOTON_URL=http://photon:2322` and
`OSRM_URL=http://osrm:5000` on `dispatch-service`.

Photon downloads its release jar on first start, imports the mounted Nairobi
fixture into `photon_data`, and then serves on port 2322. Later starts reuse the
volume. The first `dispatch-service` start also compiles `uber/h3-go`'s C
sources (cgo), so allow several minutes for the container to become healthy.

To rebuild only the Photon database:

```powershell
docker compose -f infra/docker-compose.yml -f infra/docker-compose.geo.yml rm -sf photon
docker volume rm infra_photon_data
docker compose -f infra/docker-compose.yml -f infra/docker-compose.geo.yml up -d photon
```

The volume name may be prefixed by the Compose project name (for example
`ehub_ecosystem_photon_data`). Check `docker volume ls` if the short name does
not exist.

## 4. Smoke-test the providers

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File infra/geo/smoke.ps1
```

The script checks the OSRM route response, Photon search, and the public gateway
route endpoint. It prints the polyline length and distance/duration so you can
confirm the mobile map has a real road path to decode.

## Notes

- Public OSM data is ODbL-licensed; keep the OpenStreetMap attribution visible in
  both apps.
- These containers are for development. For production, use a managed routing
  service or a properly sized OSRM/Photon deployment with updated extracts.
- The OSRM image has no shell HTTP client, which is why its healthcheck uses
  bash's `/dev/tcp` instead of `curl`.
- The generated Photon fixture is intentionally small; it is enough for
  autocomplete smoke tests, not for production geocoding coverage.
