# Aviasales data fetching script
from __future__ import annotations

import argparse
import json
import logging
import os
import sys
from pathlib import Path

from aviasales.client import AviasalesAPIError, AviasalesClient, RouteSpec, push_observations_to_backend

logging.basicConfig(
    level=logging.INFO,
    format="%(asctime)s %(levelname)s %(message)s",
)
logger = logging.getLogger("fetch_aviasales")


def parse_route_map(entries: list[str]) -> dict[str, int]:
    mapping: dict[str, int] = {}
    for entry in entries:
        if "=" not in entry:
            raise ValueError(f"Expected ORIGIN-DEST=ROUTE_ID, got {entry!r}")
        route_part, id_part = entry.split("=", 1)
        spec = RouteSpec.parse(route_part)
        mapping[spec.label()] = int(id_part)
    return mapping


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        description="Fetch flight ticket price observations from Aviasales / Travelpayouts API to JSONL.",
    )
    parser.add_argument(
        "--route",
        action="append",
        dest="routes",
        required=True,
        help="Route in ORIGIN:DEST or ORIGIN-DEST format (can be repeated, MVP default max 5).",
    )
    parser.add_argument("--months", type=int, default=3, help="Number of upcoming months to query (default: 3).")
    parser.add_argument("--currency", default="rub", help="3-letter currency code (default: rub).")
    parser.add_argument("--round-trip", action="store_true", help="Query round-trip prices instead of one-way.")
    parser.add_argument("--limit", type=int, default=1000, help="Max results per request (1..1000).")
    parser.add_argument("--max-routes", type=int, default=5, help="MVP safety cap on routes (0 to disable).")
    parser.add_argument(
        "--output",
        default="price_observations.jsonl",
        help="Output JSONL file path (default: price_observations.jsonl).",
    )
    parser.add_argument(
        "--overwrite",
        action="store_true",
        help="Overwrite output file instead of appending.",
    )
    parser.add_argument("--base-url", default=os.getenv("AVIASALES_BASE_URL", "https://api.travelpayouts.com"))
    parser.add_argument("--push-backend-url", default="", help="Optional Go backend URL to push snapshots.")
    parser.add_argument(
        "--route-map",
        action="append",
        default=[],
        help="Optional mapping ORIGIN-DEST=ROUTE_ID when --push-backend-url is used.",
    )
    return parser


def main(argv: list[str] | None = None) -> int:
    parser = build_parser()
    args = parser.parse_args(argv)

    routes = [RouteSpec.parse(r) for r in args.routes]
    if args.max_routes > 0 and len(routes) > args.max_routes:
        logger.error("Route count (%d) exceeds MVP limit (%d)", len(routes), args.max_routes)
        return 2

    try:
        client = AviasalesClient(base_url=args.base_url)
        observations = client.collect_routes_months(
            routes,
            months_ahead=args.months,
            currency=args.currency,
            one_way=not args.round_trip,
            limit=args.limit,
        )
    except (ValueError, AviasalesAPIError) as exc:
        logger.error("Failed to fetch observations: %s", exc)
        return 1

    out_path = Path(args.output)
    out_path.parent.mkdir(parents=True, exist_ok=True)
    mode = "w" if args.overwrite else "a"
    with out_path.open(mode, encoding="utf-8") as fh:
        for row in observations:
            fh.write(json.dumps(row, ensure_ascii=False) + "\n")

    logger.info("Saved %d observations to %s", len(observations), out_path)

    if args.push_backend_url:
        internal_key = os.getenv("INTERNAL_API_KEY", "").strip()
        if not internal_key:
            logger.error("INTERNAL_API_KEY is required when --push-backend-url is set")
            return 2
        route_map = parse_route_map(args.route_map)
        sent, failed = push_observations_to_backend(
            observations,
            args.push_backend_url,
            route_map,
            internal_api_key=internal_key,
        )
        logger.info("Backend push finished: sent=%d failed=%d", sent, failed)
        if failed > 0 and sent == 0:
            return 1

    return 0


if __name__ == "__main__":
    sys.exit(main())
