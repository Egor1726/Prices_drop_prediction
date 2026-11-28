from __future__ import annotations

import csv
import json
import os
import sys
import threading
from datetime import datetime, timedelta, timezone
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path
from unittest.mock import patch

import pytest

SCRIPTS_DIR = Path(__file__).resolve().parents[1]
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPTS_DIR))

from aviasales.client import AviasalesClient  # noqa: E402
from run_collector import CollectorConfig, parse_interval_seconds, run_collection_cycle  # noqa: E402


class _CombinedMockHandler(BaseHTTPRequestHandler):
    pushed_snapshots: list[dict] = []

    def do_GET(self) -> None:  # noqa: N802
        if self.path.startswith("/api/v1/internal/routes"):
            if self.headers.get("X-Internal-API-Key") != "internal-key-24chars-ok":
                self.send_response(401)
                self.end_headers()
                return
            payload = {
                "routes": [
                    {"route_id": 7, "origin": "LED", "destination": "MOW", "is_active": True},
                ],
                "count": 1,
            }
            body = json.dumps(payload).encode("utf-8")
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(body)
            return

        if self.path.startswith("/v2/prices/latest"):
            depart = (datetime.now(timezone.utc) + timedelta(days=15)).strftime("%Y-%m-%dT12:00:00+03:00")
            payload = {
                "success": True,
                "currency": "rub",
                "data": [
                    {
                        "depart_date": depart,
                        "origin": "LED",
                        "destination": "MOW",
                        "gate": "SuperKassa",
                        "return_date": "",
                        "found_at": datetime.now(timezone.utc).isoformat(),
                        "trip_class": 0,
                        "value": 2150,
                        "number_of_changes": 0,
                        "duration": 90,
                        "distance": 598,
                        "show_to_affiliates": True,
                        "actual": True,
                    }
                ],
            }
            body = json.dumps(payload).encode("utf-8")
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(body)
            return

        self.send_response(404)
        self.end_headers()

    def do_POST(self) -> None:  # noqa: N802
        if self.path == "/api/v1/internal/snapshots":
            if self.headers.get("X-Internal-API-Key") != "internal-key-24chars-ok":
                self.send_response(401)
                self.end_headers()
                return
            length = int(self.headers.get("Content-Length", "0"))
            body = json.loads(self.rfile.read(length).decode("utf-8"))
            _CombinedMockHandler.pushed_snapshots.append(body)
            self.send_response(201)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(b'{"snapshot":{}}')
            return

        self.send_response(404)
        self.end_headers()

    def log_message(self, format: str, *args: object) -> None:  # noqa: A003
        return


@pytest.fixture()
def mock_servers():
    _CombinedMockHandler.pushed_snapshots = []
    server = HTTPServer(("127.0.0.1", 0), _CombinedMockHandler)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    try:
        host, port = server.server_address
        yield f"http://{host}:{port}"
    finally:
        server.shutdown()
        server.server_close()


def test_parse_interval_seconds() -> None:
    assert parse_interval_seconds("3h") == 10800.0
    assert parse_interval_seconds("30m") == 1800.0
    assert parse_interval_seconds("45s") == 45.0
    assert parse_interval_seconds("120") == 120.0
    assert parse_interval_seconds("1d") == 86400.0

    with pytest.raises(ValueError):
        parse_interval_seconds("0h")
    with pytest.raises(ValueError):
        parse_interval_seconds("invalid")


def test_collector_config_enforces_mvp_route_limit() -> None:
    env = {
        "AVIASALES_API_TOKEN": "tok",
        "AVIASALES_ROUTES": "LED:MOW,LED:AER,LED:KZN,LED:OVB,LED:SVX,LED:MRV",
        "AVIASALES_MAX_ROUTES": "5",
        "AUTO_DISCOVER_ROUTES": "false",
    }
    with patch.dict(os.environ, env, clear=True):
        with pytest.raises(ValueError, match="AVIASALES_MAX_ROUTES"):
            CollectorConfig.from_env()


def test_collector_cycle_discovers_routes_pushes_snapshots_and_updates_csv(
    mock_servers: str,
    tmp_path: Path,
) -> None:
    jsonl_path = tmp_path / "obs.jsonl"
    csv_path = tmp_path / "dataset.csv"
    hb_path = tmp_path / "hb"

    env = {
        "AVIASALES_API_TOKEN": "aviasales-secret",
        "AVIASALES_BASE_URL": mock_servers,
        "BACKEND_URL": mock_servers,
        "INTERNAL_API_KEY": "internal-key-24chars-ok",
        "AUTO_DISCOVER_ROUTES": "true",
        "POLL_INTERVAL": "1h",
        "AVIASALES_MONTHS": "1",
        "REQUEST_PAUSE_SECONDS": "0",
        "OUTPUT_JSONL_PATH": str(jsonl_path),
        "OUTPUT_CSV_PATH": str(csv_path),
        "CSV_DEDUPE_MODE": "min_price",
        "CSV_ONLY_ACTUAL": "true",
        "CSV_MIN_DAYS_TO_DEPARTURE": "0",
        "CSV_MAX_DAYS_TO_DEPARTURE": "60",
        "HEARTBEAT_FILE": str(hb_path),
        "RUN_ONCE": "true",
    }

    with patch.dict(os.environ, env, clear=True):
        cfg = CollectorConfig.from_env()
        client = AviasalesClient(api_token=cfg.api_token, base_url=cfg.base_url)
        count = run_collection_cycle(cfg, client)

    assert count == 1
    assert jsonl_path.is_file()
    assert csv_path.is_file()
    assert hb_path.is_file()
    assert len(_CombinedMockHandler.pushed_snapshots) == 1
    assert _CombinedMockHandler.pushed_snapshots[0]["route_id"] == 7
    assert _CombinedMockHandler.pushed_snapshots[0]["price"] == 2150.0

    with csv_path.open("r", encoding="utf-8") as fh:
        rows = list(csv.DictReader(fh))
    assert len(rows) == 1
    assert rows[0]["route"] == "LED-MOW"
    assert rows[0]["price"] == "2150"
