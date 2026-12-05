from __future__ import annotations

import argparse
import logging
import sys
from pathlib import Path

from converter.jsonl_to_csv import convert_jsonl_files

logging.basicConfig(
    level=logging.INFO,
    format="%(asctime)s %(levelname)s %(message)s",
)
logger = logging.getLogger("convert_to_csv")


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        description="Convert Aviasales JSONL price observations into an ML-ready CSV dataset.",
    )
    parser.add_argument(
        "--input",
        dest="inputs",
        action="append",
        required=True,
        help="Input JSONL file path (can be repeated).",
    )
    parser.add_argument(
        "--output",
        required=True,
        help="Output CSV file path.",
    )
    parser.add_argument(
        "--dedupe",
        choices=("none", "min_price"),
        default="none",
        help="Deduplicate by (observed_date, origin, destination, depart_date, transfers) keeping cheapest price.",
    )
    parser.add_argument(
        "--only-actual",
        action="store_true",
        help="Keep only rows where raw.actual is true.",
    )
    parser.add_argument(
        "--min-days-to-departure",
        type=int,
        default=None,
        help="Optional minimum days_to_departure filter (e.g. 0).",
    )
    parser.add_argument(
        "--max-days-to-departure",
        type=int,
        default=None,
        help="Optional maximum days_to_departure filter (e.g. 60 for 60-day horizon).",
    )
    parser.add_argument(
        "--route",
        dest="routes",
        action="append",
        default=None,
        help="Filter to specific route(s) like LED-MOW or LED:MOW.",
    )
    parser.add_argument(
        "--strict",
        action="store_true",
        help="Fail immediately on malformed JSONL lines instead of skipping.",
    )
    return parser


def main(argv: list[str] | None = None) -> int:
    parser = build_parser()
    args = parser.parse_args(argv)

    input_paths = [Path(p) for p in args.inputs]
    for p in input_paths:
        if not p.is_file():
            logger.error("Input file not found: %s", p)
            return 2

    try:
        stats = convert_jsonl_files(
            input_paths,
            Path(args.output),
            dedupe_mode=args.dedupe,
            only_actual=args.only_actual,
            min_days_to_departure=args.min_days_to_departure,
            max_days_to_departure=args.max_days_to_departure,
            routes=set(args.routes) if args.routes else None,
            strict=args.strict,
        )
    except ValueError as exc:
        logger.error("Conversion failed: %s", exc)
        return 1

    logger.info(
        "Conversion complete: total_lines=%d parsed=%d filtered_out=%d deduplicated_out=%d skipped_malformed=%d written=%d",
        stats.total_lines,
        stats.parsed_rows,
        stats.filtered_out,
        stats.deduplicated_out,
        stats.skipped_malformed,
        stats.written_rows,
    )
    return 0


if __name__ == "__main__":
    sys.exit(main())

