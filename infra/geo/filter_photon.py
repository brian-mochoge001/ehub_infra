#!/usr/bin/env python3
"""Filter a Photon JSONL dump to a bounding box.

Photon 1.3.0 sends bulk requests of up to 10,000 documents with a hard-coded
30-second response timeout. A full Kenya dump can exceed that on a small local
Docker VM, so the local compose profile uses this script to build a smaller
Nairobi fixture. The header and country-info records are preserved because the
Photon importer expects them.
"""

import argparse
import json
import sys


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--input", required=True)
    parser.add_argument("--output", required=True)
    parser.add_argument("--min-lat", type=float, default=-1.31)
    parser.add_argument("--max-lat", type=float, default=-1.24)
    parser.add_argument("--min-lon", type=float, default=36.78)
    parser.add_argument("--max-lon", type=float, default=36.88)
    parser.add_argument("--max-docs", type=int, default=1800)
    args = parser.parse_args()

    written = 0
    with open(args.input, "r", encoding="utf-8") as src, open(
        args.output, "w", encoding="utf-8", newline="\n"
    ) as dst:
        for line in src:
            try:
                obj = json.loads(line)
            except json.JSONDecodeError:
                continue

            if obj.get("type") in ("NominatimDumpFile", "CountryInfo"):
                dst.write(line)
                continue
            if obj.get("type") != "Place":
                continue

            content = obj.get("content") or []
            if not content:
                continue
            centroid = content[0].get("centroid") or []
            if len(centroid) < 2:
                continue
            lon, lat = centroid[0], centroid[1]
            if not (
                args.min_lat <= lat <= args.max_lat
                and args.min_lon <= lon <= args.max_lon
            ):
                continue

            dst.write(line)
            written += 1
            if written >= args.max_docs:
                break

    if written == 0:
        print("no places matched the bounding box", file=sys.stderr)
        return 1

    print(f"wrote {written} places")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
