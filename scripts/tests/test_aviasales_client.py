from __future__ import annotations

import json
import os
import sys
import threading
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path
from unittest.mock import patch

import pytest

SCRIPTS_DIR = Path(__file__).resolve().parents[1]
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPTS_DIR))

from aviasales.client import AviasalesAPIError, AviasalesClient, RouteSpec  # noqa: E402
from fetch_aviasales import main as cli_main  # noqa: E402


class _MockAviasalesHandler(BaseHTTPRequestHandler):
    attempts = 0
    seen_tokens: list[str | None] = []
    seen_queries: list[str] = []

    def do_GET(self) -> None:  # noqa: N802
        _MockAviasalesHandler.attempts += 1
        _MockAviasalesHandler.seen_tokens.append(self.headers.get("X-Access-Token"))
        _MockAviasalesHandler.seen_queries.append(self.path)

        if _MockAviasalesHandler.attempts == 1:
            self.send_response(503)
            self.end_headers()
            self.wfile.write(b"temporary unavailable")
            return

        payload = {
            "success": True,
            "currency": "rub",
            "data": [
                {
                    "depart_date": "2026-11-03T16:10:00+03:00",
                    "origin": "LED",
                    "destination": "MOW",
                    "gate": "SuperKassa",
                    "return_date": "",
                    "found_at": "2026-10-23T17:21:03Z",
                    "trip_class": 0,
                    "value": 1694,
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
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, format: str, *args: object) -> None:  # noqa: A003
        return


@pytest.fixture()
def mock_aviasales_server():
    _MockAviasalesHandler.attempts = 0
    _MockAviasalesHandler.seen_tokens = []
    _MockAviasalesHandler.seen_queries = []
    server = HTTPServer(("127.0.0.1", 0), _MockAviasalesHandler)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    try:
        host, port = server.server_address
        yield f"http://{host}:{port}"
    finally:
        server.shutdown()
        server.server_close()


def test_route_spec_validation() -> None:
    r = RouteSpec.parse("led:mow")
    assert r.origin == "LED"
    assert r.destination == "MOW"

    with pytest.raises(ValueError):
        RouteSpec.parse("LED:LED")
    with pytest.raises(ValueError):
        RouteSpec.parse("INVALID")


def test_client_requires_token() -> None:
    with patch.dict(os.environ, {}, clear=True):
        with pytest.raises(ValueError, match="AVIASALES_API_TOKEN"):
            AviasalesClient(api_token="")


def test_client_retries_and_normalizes_jsonl_schema(mock_aviasales_server: str) -> None:
    client = AviasalesClient(
        api_token="test-token-123",
        base_url=mock_aviasales_server,
        max_retries=3,
        retry_backoff_seconds=0.01,
    )
    rows = client.get_latest_prices(
        "LED",
        "MOW",
        beginning_of_period="2026-11-01",
        fetched_at="2026-10-23T17:32:59+00:00",
    )

    assert len(rows) == 1
    row = rows[0]
    assert _MockAviasalesHandler.attempts == 2
    assert _MockAviasalesHandler.seen_tokens == ["test-token-123", "test-token-123"]
    assert row["source"] == "get_latest_prices"
    assert row["price"] == 1694
    assert row["currency"] == "rub"
    assert row["origin"] == "LED"
    assert row["destination"] == "MOW"
    assert row["transfers"] == 0
    assert row["departure_date"] == "2026-11-03T16:10:00+03:00"
    assert row["raw"]["gate"] == "SuperKassa"


def test_cli_writes_jsonl_and_enforces_mvp_route_cap(mock_aviasales_server: str, tmp_path: Path) -> None:
    out_file = tmp_path / "obs.jsonl"
    with patch.dict(os.environ, {"AVIASALES_API_TOKEN": "cli-secret-token"}):
        rc = cli_main([
            "--route", "LED:MOW",
            "--months", "1",
            "--base-url", mock_aviasales_server,
            "--output", str(out_file),
            "--overwrite",
        ])
    assert rc == 0
    lines = out_file.read_text(encoding="utf-8").strip().splitlines()
    assert len(lines) == 1
    parsed = json.loads(lines[0])
    assert parsed["origin"] == "LED"
    assert parsed["destination"] == "MOW"

    # Exceeding MVP 5-route cap returns exit code 2
    with patch.dict(os.environ, {"AVIASALES_API_TOKEN": "cli-secret-token"}):
        rc_limit = cli_main([
            "--route", "LED:MOW",
            "--route", "LED:AER",
            "--route", "LED:KGD",
            "--route", "LED:KZN",
            "--route", "LED:SVX",
            "--route", "LED:OVB",
            "--base-url", mock_aviasales_server,
            "--output", str(out_file),
        ])
    assert rc_limit == 2


def test_client_raises_on_401(mock_aviasales_server: str) -> None:
    with patch.object(AviasalesClient, "_request_json", side_effect=AviasalesAPIError("Unauthorized", status_code=401)):
        client = AviasalesClient(api_token="bad", base_url=mock_aviasales_server)
        with pytest.raises(AviasalesAPIError) as exc_info:
            client.get_latest_prices("LED", "MOW")
        assert exc_info.value.status_code == 401
