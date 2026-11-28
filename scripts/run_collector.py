from __future__ import annotations

import json
import logging
import os
import re
import signal
import sys
import threading
import time
from dataclasses import dataclass
from pathlib import Path

from aviasales.client import (
    AviasalesAPIError,
    AviasalesClient,
    RouteSpec,
    fetch_active_routes_from_backend,
    push_observations_to_backend,
)
from converter.jsonl_to_csv import convert_jsonl_files

logging.basicConfig(
    level=logging.INFO,
    format="%(asctime)s %(levelname)s %(message)s",
)
logger = logging.getLogger("collector")

_DURATION_RE = re.compile(r"^(\d+(?:\.\d+)?)\s*(s|m|h|d)?$", re.IGNORECASE)
_DURATION_MULTIPLIERS = {
    None: 1.0,
    "s": 1.0,
    "m": 60.0,
    "h": 3600.0,
    "d": 86400.0,
}


def parse_interval_seconds(raw: str) -> float:
    """Parse duration like '3h', '30m', '60s', or '10800' into seconds."""
    text = raw.strip()
    if not text:
        raise ValueError("POLL_INTERVAL cannot be empty")
    match = _DURATION_RE.match(text)
    if not match:
        raise ValueError(f"Invalid POLL_INTERVAL format: {raw!r} (expected e.g. 3h, 30m, 60s)")
    amount = float(match.group(1))
    unit = match.group(2).lower() if match.group(2) else None
    seconds = amount * _DURATION_MULTIPLIERS[unit]
    if seconds <= 0:
        raise ValueError("POLL_INTERVAL must be greater than 0")
    return seconds


def _env_bool(name: str, default: bool) -> bool:
    raw = os.getenv(name)
    if raw is None or raw.strip() == "":
        return default
    return raw.strip().lower() in ("1", "true", "yes", "on")


def _env_int(name: str, default: int) -> int:
    raw = os.getenv(name)
    if raw is None or raw.strip() == "":
        return default
    return int(raw.strip())


def _env_optional_int(name: str, default: int | None) -> int | None:
    raw = os.getenv(name)
    if raw is None or raw.strip() == "":
        return default
    return int(raw.strip())


def _env_float(name: str, default: float) -> float:
    raw = os.getenv(name)
    if raw is None or raw.strip() == "":
        return default
    return float(raw.strip())


def parse_routes_csv(raw: str) -> list[RouteSpec]:
    items: list[RouteSpec] = []
    for part in raw.split(","):
        cleaned = part.strip()
        if cleaned:
            items.append(RouteSpec.parse(cleaned))
    return items


def parse_route_map_csv(raw: str) -> dict[str, int]:
    mapping: dict[str, int] = {}
    for part in raw.split(","):
        cleaned = part.strip()
        if not cleaned:
            continue
        if "=" not in cleaned:
            raise ValueError(f"Expected ORIGIN-DEST=ROUTE_ID in ROUTE_MAP, got {cleaned!r}")
        route_part, id_part = cleaned.split("=", 1)
        spec = RouteSpec.parse(route_part)
        mapping[spec.label()] = int(id_part.strip())
    return mapping


@dataclass(frozen=True)
class CollectorConfig:
    api_token: str
    base_url: str
    routes: list[RouteSpec]
    auto_discover_routes: bool
    backend_url: str
    internal_api_key: str
    route_map: dict[str, int]
    poll_interval_seconds: float
    months_ahead: int
    currency: str
    one_way: bool
    limit: int
    max_routes: int
    request_pause_seconds: float
    output_jsonl_path: Path
    output_csv_path: Path | None
    csv_dedupe_mode: str
    csv_only_actual: bool
    csv_min_days_to_departure: int | None
    csv_max_days_to_departure: int | None
    heartbeat_path: Path
    run_once: bool

    @classmethod
    def from_env(cls) -> CollectorConfig:
        api_token = (os.getenv("AVIASALES_API_TOKEN") or os.getenv("TRAVELPAYOUTS_TOKEN") or "").strip()
        if not api_token:
            raise ValueError("AVIASALES_API_TOKEN (or TRAVELPAYOUTS_TOKEN) is required")

        base_url = os.getenv("AVIASALES_BASE_URL", "https://api.travelpayouts.com").strip()
        routes = parse_routes_csv(os.getenv("AVIASALES_ROUTES", ""))
        backend_url = os.getenv("BACKEND_URL", "").strip().rstrip("/")
        internal_api_key = os.getenv("INTERNAL_API_KEY", "").strip()
        auto_discover = _env_bool("AUTO_DISCOVER_ROUTES", bool(backend_url and internal_api_key))
        route_map = parse_route_map_csv(os.getenv("ROUTE_MAP", ""))
        poll_interval_seconds = parse_interval_seconds(os.getenv("POLL_INTERVAL", "3h"))
        months_ahead = _env_int("AVIASALES_MONTHS", 3)
        currency = os.getenv("AVIASALES_CURRENCY", "rub").strip().lower()
        one_way = _env_bool("AVIASALES_ONE_WAY", True)
        limit = _env_int("AVIASALES_LIMIT", 1000)
        max_routes = _env_int("AVIASALES_MAX_ROUTES", 5)
        request_pause = _env_float("REQUEST_PAUSE_SECONDS", 0.25)

        output_jsonl = Path(os.getenv("OUTPUT_JSONL_PATH", "/data/price_observations.jsonl"))
        csv_raw = os.getenv("OUTPUT_CSV_PATH", "/data/observations.csv").strip()
        output_csv = Path(csv_raw) if csv_raw else None

        csv_dedupe = os.getenv("CSV_DEDUPE_MODE", "min_price").strip()
        csv_only_actual = _env_bool("CSV_ONLY_ACTUAL", True)
        csv_min_dtd = _env_optional_int("CSV_MIN_DAYS_TO_DEPARTURE", 0)
        csv_max_dtd = _env_optional_int("CSV_MAX_DAYS_TO_DEPARTURE", 60)

        heartbeat_path = Path(os.getenv("HEARTBEAT_FILE", "/tmp/collector_heartbeat"))
        run_once = _env_bool("RUN_ONCE", False)

        if max_routes > 0 and len(routes) > max_routes:
            raise ValueError(f"AVIASALES_ROUTES count ({len(routes)}) exceeds AVIASALES_MAX_ROUTES ({max_routes})")
        if not auto_discover and not routes:
            raise ValueError("Specify AVIASALES_ROUTES or enable AUTO_DISCOVER_ROUTES with BACKEND_URL + INTERNAL_API_KEY")

        return cls(
            api_token=api_token,
            base_url=base_url,
            routes=routes,
            auto_discover_routes=auto_discover,
            backend_url=backend_url,
            internal_api_key=internal_api_key,
            route_map=route_map,
            poll_interval_seconds=poll_interval_seconds,
            months_ahead=months_ahead,
            currency=currency,
            one_way=one_way,
            limit=limit,
            max_routes=max_routes,
            request_pause_seconds=request_pause,
            output_jsonl_path=output_jsonl,
            output_csv_path=output_csv,
            csv_dedupe_mode=csv_dedupe,
            csv_only_actual=csv_only_actual,
            csv_min_days_to_departure=csv_min_dtd,
            csv_max_days_to_departure=csv_max_dtd,
            heartbeat_path=heartbeat_path,
            run_once=run_once,
        )


def _touch_heartbeat(path: Path) -> None:
    try:
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(str(int(time.time())), encoding="utf-8")
    except OSError as exc:
        logger.warning("Failed to write heartbeat file %s: %s", path, exc)


def run_collection_cycle(cfg: CollectorConfig, client: AviasalesClient) -> int:
    """Execute one Aviasales collection + optional backend push + CSV conversion cycle."""
    routes = list(cfg.routes)
    route_map = dict(cfg.route_map)

    if cfg.auto_discover_routes and cfg.backend_url and cfg.internal_api_key:
        try:
            discovered_routes, discovered_map = fetch_active_routes_from_backend(
                cfg.backend_url,
                cfg.internal_api_key,
            )
            if discovered_routes:
                routes = discovered_routes
                route_map.update(discovered_map)
                logger.info("Discovered %d active routes from backend", len(routes))
        except Exception as exc:
            logger.warning("Route auto-discovery failed, falling back to AVIASALES_ROUTES: %s", exc)

    if cfg.max_routes > 0 and len(routes) > cfg.max_routes:
        logger.warning("Trimming routes (%d) to MVP limit (%d)", len(routes), cfg.max_routes)
        routes = routes[: cfg.max_routes]

    if not routes:
        logger.info("No active routes to poll in this cycle")
        _touch_heartbeat(cfg.heartbeat_path)
        return 0

    observations = client.collect_routes_months(
        routes,
        months_ahead=cfg.months_ahead,
        currency=cfg.currency,
        one_way=cfg.one_way,
        limit=cfg.limit,
        pause_between_requests=cfg.request_pause_seconds,
    )

    cfg.output_jsonl_path.parent.mkdir(parents=True, exist_ok=True)
    with cfg.output_jsonl_path.open("a", encoding="utf-8") as fh:
        for row in observations:
            fh.write(json.dumps(row, ensure_ascii=False) + "\n")
    logger.info("Appended %d observations to %s", len(observations), cfg.output_jsonl_path)

    if cfg.backend_url and cfg.internal_api_key and route_map:
        sent, failed = push_observations_to_backend(
            observations,
            cfg.backend_url,
            route_map,
            internal_api_key=cfg.internal_api_key,
        )
        logger.info("Backend snapshot push complete: sent=%d failed=%d", sent, failed)

    if cfg.output_csv_path is not None and cfg.output_jsonl_path.is_file():
        stats = convert_jsonl_files(
            [cfg.output_jsonl_path],
            cfg.output_csv_path,
            dedupe_mode=cfg.csv_dedupe_mode,
            only_actual=cfg.csv_only_actual,
            min_days_to_departure=cfg.csv_min_days_to_departure,
            max_days_to_departure=cfg.csv_max_days_to_departure,
        )
        logger.info(
            "Updated CSV %s: written=%d filtered_out=%d deduplicated_out=%d",
            cfg.output_csv_path,
            stats.written_rows,
            stats.filtered_out,
            stats.deduplicated_out,
        )

    _touch_heartbeat(cfg.heartbeat_path)
    return len(observations)


def main() -> int:
    try:
        cfg = CollectorConfig.from_env()
    except ValueError as exc:
        logger.error("Invalid collector configuration: %s", exc)
        return 2

    client = AviasalesClient(api_token=cfg.api_token, base_url=cfg.base_url)
    stop_event = threading.Event()

    def _handle_signal(signum: int, _frame: object) -> None:
        logger.info("Received signal %d, stopping collector", signum)
        stop_event.set()

    signal.signal(signal.SIGINT, _handle_signal)
    if hasattr(signal, "SIGTERM"):
        signal.signal(signal.SIGTERM, _handle_signal)

    logger.info(
        "Aviasales collector started (poll_interval=%.0fs, months=%d, max_routes=%d, auto_discover=%s)",
        cfg.poll_interval_seconds,
        cfg.months_ahead,
        cfg.max_routes,
        cfg.auto_discover_routes,
    )

    while not stop_event.is_set():
        try:
            run_collection_cycle(cfg, client)
        except AviasalesAPIError as exc:
            logger.error("Collection cycle failed with API error: %s", exc)
        except Exception:
            logger.exception("Unexpected error during collection cycle")

        if cfg.run_once:
            break
        stop_event.wait(cfg.poll_interval_seconds)

    logger.info("Aviasales collector stopped cleanly")
    return 0


if __name__ == "__main__":
    sys.exit(main())
