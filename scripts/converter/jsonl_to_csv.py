from __future__ import annotations

import csv
import json
from dataclasses import dataclass
from datetime import date, datetime, timezone
from pathlib import Path
from typing import Any, Iterable

CSV_COLUMNS: list[str] = [
    "fetched_at",
    "observed_date",
    "observed_hour",
    "source",
    "origin",
    "destination",
    "route",
    "depart_date",
    "departure_at",
    "return_date",
    "is_round_trip",
    "price",
    "currency",
    "transfers",
    "duration_min",
    "distance_km",
    "gate",
    "trip_class",
    "actual",
    "show_to_affiliates",
    "found_at",
    "days_to_departure",
    "found_age_minutes",
    "depart_dayofweek",
    "depart_month",
    "is_weekend_departure",
    "price_per_km",
    "price_per_min",
]

_FORMULA_PREFIXES = ("=", "+", "-", "@", "\t", "\r")


@dataclass
class ConversionStats:
    total_lines: int = 0
    parsed_rows: int = 0
    filtered_out: int = 0
    deduplicated_out: int = 0
    skipped_malformed: int = 0
    written_rows: int = 0


def _parse_iso_datetime(value: str | None) -> datetime | None:
    if not value or not isinstance(value, str):
        return None
    text = value.strip()
    if not text:
        return None
    if text.endswith("Z"):
        text = text[:-1] + "+00:00"
    try:
        dt = datetime.fromisoformat(text)
    except ValueError:
        return None
    if dt.tzinfo is None:
        return dt.replace(tzinfo=timezone.utc)
    return dt


def _parse_date_only(value: str | None) -> date | None:
    dt = _parse_iso_datetime(value)
    if dt is not None:
        return dt.date()
    if value and isinstance(value, str) and len(value.strip()) >= 10:
        try:
            return date.fromisoformat(value.strip()[:10])
        except ValueError:
            return None
    return None


def _sanitize_csv_text(value: Any) -> str:
    if value is None:
        return ""
    text = str(value).strip()
    if text and text[0] in _FORMULA_PREFIXES:
        return "'" + text
    return text


def _bool_flag(value: Any) -> str:
    if value is None:
        return ""
    return "1" if bool(value) else "0"


def parse_observation(record: dict[str, Any]) -> dict[str, Any]:
    """Flatten one JSONL observation and derive ML features for price-drop prediction."""
    raw = record.get("raw") if isinstance(record.get("raw"), dict) else {}

    fetched_raw = str(record.get("fetched_at") or "")
    fetched_dt = _parse_iso_datetime(fetched_raw)
    observed_date = fetched_dt.astimezone(timezone.utc).date() if fetched_dt else None
    observed_hour = fetched_dt.astimezone(timezone.utc).hour if fetched_dt else ""

    origin = str(record.get("origin") or raw.get("origin") or "").strip().upper()
    destination = str(record.get("destination") or raw.get("destination") or "").strip().upper()
    if not origin or not destination:
        raise ValueError("Missing origin or destination")

    price_val = record.get("price")
    if price_val is None:
        price_val = raw.get("value")
    if price_val is None:
        raise ValueError("Missing price")
    price = float(price_val)
    if price <= 0:
        raise ValueError(f"Non-positive price: {price}")

    currency = str(record.get("currency") or "rub").strip().upper()
    departure_at = str(record.get("departure_date") or raw.get("depart_date") or "").strip()
    depart_dt = _parse_iso_datetime(departure_at)
    depart_date = _parse_date_only(departure_at)
    if depart_date is None:
        raise ValueError(f"Invalid departure_date: {departure_at!r}")

    return_at = str(record.get("return_date") or raw.get("return_date") or "").strip()
    return_date = _parse_date_only(return_at)
    is_round_trip = 1 if return_date is not None else 0

    transfers_raw = record.get("transfers")
    if transfers_raw is None:
        transfers_raw = raw.get("number_of_changes", 0)
    transfers = int(transfers_raw)

    duration_raw = raw.get("duration")
    duration_min = int(duration_raw) if duration_raw is not None else None

    distance_raw = raw.get("distance")
    distance_km = int(distance_raw) if distance_raw is not None else None

    found_at_str = str(record.get("found_at") or raw.get("found_at") or "").strip()
    found_dt = _parse_iso_datetime(found_at_str)

    days_to_departure: int | str = ""
    if observed_date is not None:
        days_to_departure = (depart_date - observed_date).days

    found_age_minutes: float | str = ""
    if fetched_dt is not None and found_dt is not None:
        found_age_minutes = round((fetched_dt - found_dt).total_seconds() / 60.0, 2)

    depart_dow = depart_date.weekday()
    is_weekend = 1 if depart_dow in (5, 6) else 0

    price_display: int | float = int(price) if price.is_integer() else round(price, 2)
    price_per_km = round(price / distance_km, 4) if distance_km and distance_km > 0 else ""
    price_per_min = round(price / duration_min, 4) if duration_min and duration_min > 0 else ""

    return {
        "fetched_at": fetched_raw,
        "observed_date": observed_date.isoformat() if observed_date else "",
        "observed_hour": observed_hour,
        "source": _sanitize_csv_text(record.get("source") or ""),
        "origin": origin,
        "destination": destination,
        "route": f"{origin}-{destination}",
        "depart_date": depart_date.isoformat(),
        "departure_at": depart_dt.isoformat() if depart_dt else departure_at,
        "return_date": return_date.isoformat() if return_date else "",
        "is_round_trip": is_round_trip,
        "price": price_display,
        "currency": currency,
        "transfers": transfers,
        "duration_min": duration_min if duration_min is not None else "",
        "distance_km": distance_km if distance_km is not None else "",
        "gate": _sanitize_csv_text(raw.get("gate")),
        "trip_class": int(raw["trip_class"]) if raw.get("trip_class") is not None else "",
        "actual": _bool_flag(raw.get("actual")),
        "show_to_affiliates": _bool_flag(raw.get("show_to_affiliates")),
        "found_at": found_at_str,
        "days_to_departure": days_to_departure,
        "found_age_minutes": found_age_minutes,
        "depart_dayofweek": depart_dow,
        "depart_month": depart_date.month,
        "is_weekend_departure": is_weekend,
        "price_per_km": price_per_km,
        "price_per_min": price_per_min,
    }


def _passes_filters(
    row: dict[str, Any],
    *,
    only_actual: bool,
    min_days_to_departure: int | None,
    max_days_to_departure: int | None,
    routes: set[str] | None,
) -> bool:
    if only_actual and row["actual"] != "1":
        return False
    if routes and row["route"] not in routes:
        return False
    dtd = row["days_to_departure"]
    if isinstance(dtd, int):
        if min_days_to_departure is not None and dtd < min_days_to_departure:
            return False
        if max_days_to_departure is not None and dtd > max_days_to_departure:
            return False
    return True


def convert_jsonl_files(
    input_paths: Iterable[Path],
    output_path: Path,
    *,
    dedupe_mode: str = "none",
    only_actual: bool = False,
    min_days_to_departure: int | None = None,
    max_days_to_departure: int | None = None,
    routes: set[str] | None = None,
    strict: bool = False,
) -> ConversionStats:
    """Convert Aviasales JSONL observation files into an ML-ready CSV dataset."""
    if dedupe_mode not in ("none", "min_price"):
        raise ValueError(f"Unsupported dedupe_mode: {dedupe_mode!r}")

    stats = ConversionStats()
    normalized_routes = {r.strip().upper().replace(":", "-") for r in routes} if routes else None

    output_path.parent.mkdir(parents=True, exist_ok=True)
    deduped: dict[tuple[str, str, str, str, int], dict[str, Any]] = {}

    with output_path.open("w", encoding="utf-8", newline="") as csv_fh:
        writer = csv.DictWriter(csv_fh, fieldnames=CSV_COLUMNS)
        writer.writeheader()

        for path in input_paths:
            with path.open("r", encoding="utf-8") as in_fh:
                for line_no, raw_line in enumerate(in_fh, start=1):
                    line = raw_line.strip()
                    if not line:
                        continue
                    stats.total_lines += 1
                    try:
                        obj = json.loads(line)
                        if not isinstance(obj, dict):
                            raise ValueError("JSON line is not an object")
                        row = parse_observation(obj)
                    except (json.JSONDecodeError, ValueError, TypeError) as exc:
                        if strict:
                            raise ValueError(f"{path}:{line_no}: {exc}") from exc
                        stats.skipped_malformed += 1
                        continue

                    stats.parsed_rows += 1
                    if not _passes_filters(
                        row,
                        only_actual=only_actual,
                        min_days_to_departure=min_days_to_departure,
                        max_days_to_departure=max_days_to_departure,
                        routes=normalized_routes,
                    ):
                        stats.filtered_out += 1
                        continue

                    if dedupe_mode == "none":
                        writer.writerow(row)
                        stats.written_rows += 1
                    else:
                        key = (
                            str(row["observed_date"]),
                            str(row["origin"]),
                            str(row["destination"]),
                            str(row["depart_date"]),
                            int(row["transfers"]),
                        )
                        existing = deduped.get(key)
                        if existing is None:
                            deduped[key] = row
                        else:
                            stats.deduplicated_out += 1
                            if float(row["price"]) < float(existing["price"]):
                                deduped[key] = row

        if dedupe_mode == "min_price":
            ordered = sorted(
                deduped.values(),
                key=lambda r: (r["observed_date"], r["route"], r["depart_date"], r["transfers"]),
            )
            writer.writerows(ordered)
            stats.written_rows = len(ordered)

    return stats
