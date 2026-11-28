from __future__ import annotations

import csv
import json
import sys
from pathlib import Path

import pytest

SCRIPTS_DIR = Path(__file__).resolve().parents[1]
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPTS_DIR))

from convert_to_csv import main as cli_main  # noqa: E402
from converter.jsonl_to_csv import CSV_COLUMNS, convert_jsonl_files, parse_observation  # noqa: E402


def _sample_record(price: int = 1833, depart: str = "2026-10-24T12:20:00+03:00", gate: str = "SuperKassa") -> dict:
    return {
        "fetched_at": "2026-10-23T17:30:54.566781+00:00",
        "source": "get_latest_prices",
        "price": price,
        "currency": "rub",
        "origin": "LED",
        "destination": "MOW",
        "departure_date": depart,
        "return_date": "",
        "found_at": "2026-10-23T17:28:42Z",
        "transfers": 0,
        "raw": {
            "depart_date": depart,
            "origin": "LED",
            "destination": "MOW",
            "gate": gate,
            "return_date": "",
            "found_at": "2026-10-23T17:28:42Z",
            "trip_class": 0,
            "value": price,
            "number_of_changes": 0,
            "duration": 90,
            "distance": 600,
            "show_to_affiliates": True,
            "actual": True,
        },
    }


def test_parse_observation_derives_ml_features_and_sanitizes_formula() -> None:
    row = parse_observation(_sample_record(price=1800, gate="=HYPERLINK(\"bad\")"))
    assert row["route"] == "LED-MOW"
    assert row["observed_date"] == "2026-10-23"
    assert row["depart_date"] == "2026-10-24"
    assert row["days_to_departure"] == 1
    assert row["found_age_minutes"] == pytest.approx(2.2, abs=0.05)
    assert row["depart_dayofweek"] == 5  # 2026-10-24 is Saturday
    assert row["is_weekend_departure"] == 1
    assert row["price_per_km"] == pytest.approx(3.0)
    assert row["price_per_min"] == pytest.approx(20.0)
    assert row["gate"].startswith("'")


def test_convert_dedupe_min_price_and_filters(tmp_path: Path) -> None:
    in_file = tmp_path / "obs.jsonl"
    out_file = tmp_path / "out.csv"

    r1 = _sample_record(price=2500, depart="2026-11-10T10:00:00+03:00")
    r2 = _sample_record(price=1900, depart="2026-11-10T18:00:00+03:00")
    r3 = _sample_record(price=3200, depart="2027-02-20T10:00:00+03:00")  # > 60 days ahead
    in_file.write_text(
        "\n".join([json.dumps(r1), json.dumps(r2), json.dumps(r3), "{bad json"]) + "\n",
        encoding="utf-8",
    )

    stats = convert_jsonl_files(
        [in_file],
        out_file,
        dedupe_mode="min_price",
        max_days_to_departure=60,
    )
    assert stats.total_lines == 4
    assert stats.skipped_malformed == 1
    assert stats.filtered_out == 1
    assert stats.deduplicated_out == 1
    assert stats.written_rows == 1

    with out_file.open("r", encoding="utf-8") as fh:
        rows = list(csv.DictReader(fh))
    assert len(rows) == 1
    assert rows[0]["price"] == "1900"
    assert list(rows[0].keys()) == CSV_COLUMNS


def test_convert_real_sample_jsonl_if_present(tmp_path: Path) -> None:
    repo_root = Path(__file__).resolve().parents[2]
    sample_file = repo_root / "price_observations (2).jsonl"
    if not sample_file.is_file():
        pytest.skip("Sample price_observations (2).jsonl not present")

    out_csv = tmp_path / "full_sample.csv"
    rc = cli_main([
        "--input", str(sample_file),
        "--output", str(out_csv),
        "--strict",
    ])
    assert rc == 0

    with out_csv.open("r", encoding="utf-8") as fh:
        rows = list(csv.DictReader(fh))
    assert len(rows) == 2529
    assert rows[0]["origin"] == "LED"
    assert rows[0]["destination"] == "MOW"
    assert rows[0]["price"] == "1833"
