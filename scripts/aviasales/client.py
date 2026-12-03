from __future__ import annotations

import gzip
import json
import os
import re
import time
import urllib.error
import urllib.parse
import urllib.request
from dataclasses import dataclass
from datetime import date, datetime, timezone
from typing import Any

IATA_RE = re.compile(r"^[A-Z]{3}$")
CURRENCY_RE = re.compile(r"^[a-zA-Z]{3}$")
DEFAULT_BASE_URL = "https://api.travelpayouts.com"


class AviasalesAPIError(RuntimeError):
    """Raised when the Aviasales / Travelpayouts API returns an error or invalid payload."""

    def __init__(self, message: str, status_code: int | None = None) -> None:
        super().__init__(message)
        self.status_code = status_code


@dataclass(frozen=True)
class RouteSpec:
    origin: str
    destination: str

    def __post_init__(self) -> None:
        orig = self.origin.strip().upper()
        dest = self.destination.strip().upper()
        if not IATA_RE.match(orig) or not IATA_RE.match(dest):
            raise ValueError(f"Invalid IATA codes for route: {self.origin!r} -> {self.destination!r}")
        if orig == dest:
            raise ValueError(f"Origin and destination cannot match: {orig}")
        object.__setattr__(self, "origin", orig)
        object.__setattr__(self, "destination", dest)

    @classmethod
    def parse(cls, text: str) -> RouteSpec:
        sep = ":" if ":" in text else "-"
        parts = text.strip().split(sep)
        if len(parts) != 2:
            raise ValueError(f"Route must have format ORIGIN:DEST or ORIGIN-DEST, got {text!r}")
        return cls(origin=parts[0], destination=parts[1])

    def label(self) -> str:
        return f"{self.origin}-{self.destination}"


def add_months(base_date: date, months: int) -> date:
    """Return the first day of the month shifted by `months` from `base_date`."""
    total_months = (base_date.year * 12 + (base_date.month - 1)) + months
    year, zero_month = divmod(total_months, 12)
    return date(year, zero_month + 1, 1)


def normalize_latest_price(
    item: dict[str, Any],
    origin: str,
    destination: str,
    currency: str,
    fetched_at: str,
) -> dict[str, Any]:
    """Convert one `v2/prices/latest` item into the JSONL observation format."""
    transfers_raw = item.get("number_of_changes", 0)
    transfers = int(transfers_raw) if transfers_raw is not None else 0
    return {
        "fetched_at": fetched_at,
        "source": "get_latest_prices",
        "price": item.get("value"),
        "currency": currency.lower(),
        "origin": str(item.get("origin") or origin).upper(),
        "destination": str(item.get("destination") or destination).upper(),
        "departure_date": item.get("depart_date") or "",
        "return_date": item.get("return_date") or "",
        "found_at": item.get("found_at") or "",
        "transfers": transfers,
        "raw": item,
    }


class AviasalesClient:
    """Resilient client for Aviasales / Travelpayouts Data API v2/v3."""

    def __init__(
        self,
        api_token: str | None = None,
        base_url: str = DEFAULT_BASE_URL,
        timeout_seconds: float = 15.0,
        max_retries: int = 3,
        retry_backoff_seconds: float = 1.0,
    ) -> None:
        token = (api_token if api_token is not None else os.getenv("AVIASALES_API_TOKEN") or os.getenv("TRAVELPAYOUTS_TOKEN") or "").strip()
        if not token:
            raise ValueError("AVIASALES_API_TOKEN (or TRAVELPAYOUTS_TOKEN) is required")
        self._token = token
        self.base_url = base_url.rstrip("/")
        self.timeout_seconds = timeout_seconds
        self.max_retries = max(1, max_retries)
        self.retry_backoff_seconds = max(0.0, retry_backoff_seconds)

    def _request_json(self, path: str, params: dict[str, Any]) -> dict[str, Any]:
        filtered = {k: v for k, v in params.items() if v is not None and v != ""}
        query = urllib.parse.urlencode(filtered)
        url = f"{self.base_url}{path}?{query}"

        headers = {
            "X-Access-Token": self._token,
            "Accept": "application/json",
            "Accept-Encoding": "gzip",
            "User-Agent": "PricesDropPrediction-Collector/1.0",
        }

        last_err: Exception | None = None
        for attempt in range(self.max_retries):
            req = urllib.request.Request(url, headers=headers, method="GET")
            try:
                with urllib.request.urlopen(req, timeout=self.timeout_seconds) as resp:
                    raw_bytes = resp.read()
                    if resp.headers.get("Content-Encoding", "").lower() == "gzip":
                        raw_bytes = gzip.decompress(raw_bytes)
                    payload = json.loads(raw_bytes.decode("utf-8"))
                    if not isinstance(payload, dict):
                        raise AviasalesAPIError("Unexpected non-object JSON response")
                    if payload.get("success") is False:
                        raise AviasalesAPIError(str(payload.get("error") or "API returned success=false"))
                    return payload
            except urllib.error.HTTPError as exc:
                body_preview = ""
                try:
                    raw_err = exc.read(512)
                    if exc.headers and exc.headers.get("Content-Encoding", "").lower() == "gzip":
                        raw_err = gzip.decompress(raw_err)
                    body_preview = raw_err.decode("utf-8", errors="replace")
                except Exception:
                    pass

                retryable = exc.code in (429, 500, 502, 503, 504)
                last_err = AviasalesAPIError(
                    f"Aviasales HTTP {exc.code}: {body_preview or exc.reason}",
                    status_code=exc.code,
                )
                if not retryable or attempt + 1 >= self.max_retries:
                    raise last_err from exc

                wait_s = self.retry_backoff_seconds * (2**attempt)
                retry_after = exc.headers.get("Retry-After") if exc.headers else None
                if retry_after and retry_after.isdigit():
                    wait_s = min(60.0, float(retry_after))
                time.sleep(wait_s)
            except (urllib.error.URLError, TimeoutError, json.JSONDecodeError) as exc:
                last_err = AviasalesAPIError(f"Aviasales request failed: {exc}")
                if attempt + 1 >= self.max_retries:
                    raise last_err from exc
                time.sleep(self.retry_backoff_seconds * (2**attempt))

        raise last_err or AviasalesAPIError("Aviasales request failed")

    def get_latest_prices(
        self,
        origin: str,
        destination: str,
        *,
        beginning_of_period: str | None = None,
        period_type: str = "month",
        currency: str = "rub",
        one_way: bool = True,
        sorting: str = "price",
        limit: int = 1000,
        trip_class: int = 0,
        show_to_affiliates: bool = True,
        fetched_at: str | None = None,
    ) -> list[dict[str, Any]]:
        """Fetch latest cached prices from Travelpayouts `v2/prices/latest`."""
        route = RouteSpec(origin=origin, destination=destination)
        if not CURRENCY_RE.match(currency.strip()):
            raise ValueError(f"Invalid currency code: {currency!r}")
        if not 1 <= limit <= 1000:
            raise ValueError("limit must be between 1 and 1000")

        params: dict[str, Any] = {
            "origin": route.origin,
            "destination": route.destination,
            "currency": currency.lower(),
            "period_type": period_type,
            "beginning_of_period": beginning_of_period,
            "one_way": "true" if one_way else "false",
            "sorting": sorting,
            "limit": limit,
            "trip_class": trip_class,
            "show_to_affiliates": "true" if show_to_affiliates else "false",
        }
        payload = self._request_json("/v2/prices/latest", params)
        data = payload.get("data") or []
        if not isinstance(data, list):
            raise AviasalesAPIError("Expected list in `data` field")

        ts = fetched_at or datetime.now(timezone.utc).isoformat()
        resp_currency = str(payload.get("currency") or currency).lower()
        return [
            normalize_latest_price(item, route.origin, route.destination, resp_currency, ts)
            for item in data
            if isinstance(item, dict)
        ]

    def collect_routes_months(
        self,
        routes: list[RouteSpec],
        *,
        months_ahead: int = 3,
        currency: str = "rub",
        one_way: bool = True,
        limit: int = 1000,
        start_date: date | None = None,
        pause_between_requests: float = 0.25,
    ) -> list[dict[str, Any]]:
        """Collect latest prices across multiple routes and upcoming months."""
        base = start_date or datetime.now(timezone.utc).date()
        observations: list[dict[str, Any]] = []

        for route in routes:
            for offset in range(max(1, months_ahead)):
                period_start = add_months(base, offset).strftime("%Y-%m-%d")
                batch = self.get_latest_prices(
                    route.origin,
                    route.destination,
                    beginning_of_period=period_start,
                    period_type="month",
                    currency=currency,
                    one_way=one_way,
                    limit=limit,
                )
                observations.extend(batch)
                if pause_between_requests > 0:
                    time.sleep(pause_between_requests)

        return observations


def push_observations_to_backend(
    observations: list[dict[str, Any]],
    backend_url: str,
    route_id_map: dict[str, int],
    internal_api_key: str,
    timeout_seconds: float = 5.0,
) -> tuple[int, int]:
    """Optionally forward collected observations to Go backend `/api/v1/internal/snapshots`."""
    endpoint = backend_url.rstrip("/") + "/api/v1/internal/snapshots"
    sent = 0
    failed = 0

    for obs in observations:
        key = f"{obs['origin']}-{obs['destination']}"
        route_id = route_id_map.get(key)
        if route_id is None:
            continue

        dep_raw = str(obs.get("departure_date") or "")
        if len(dep_raw) < 10 or not obs.get("price"):
            continue
        depart_date = dep_raw[:10]
        raw = obs.get("raw") if isinstance(obs.get("raw"), dict) else {}

        body: dict[str, Any] = {
            "route_id": route_id,
            "depart_date": depart_date,
            "stops": int(obs.get("transfers") or 0),
            "price": float(obs["price"]),
            "currency": str(obs.get("currency") or "rub").upper(),
            "source": str(obs.get("source") or "get_latest_prices"),
        }
        ret_raw = str(obs.get("return_date") or "")
        if len(ret_raw) >= 10:
            body["return_date"] = ret_raw[:10]
        if raw.get("duration"):
            body["duration_min"] = int(raw["duration"])
        if len(dep_raw) > 10:
            body["departure_at"] = dep_raw

        req = urllib.request.Request(
            endpoint,
            data=json.dumps(body).encode("utf-8"),
            headers={
                "Content-Type": "application/json",
                "X-Internal-API-Key": internal_api_key,
            },
            method="POST",
        )
        ok = False
        for attempt in range(3):
            try:
                with urllib.request.urlopen(req, timeout=timeout_seconds) as resp:
                    ok = 200 <= resp.status < 300
                break
            except urllib.error.HTTPError as exc:
                if exc.code == 429 and attempt < 2:
                    time.sleep(1.0)  # rate limited by the backend: wait and retry
                    continue
                break
            except urllib.error.URLError:
                break
        if ok:
            sent += 1
        else:
            failed += 1
        time.sleep(0.12)  # stay under the backend limit of 10 requests per second

    return sent, failed


def fetch_active_routes_from_backend(
    backend_url: str,
    internal_api_key: str,
    timeout_seconds: float = 5.0,
) -> tuple[list[RouteSpec], dict[str, int]]:
    """Fetch active tracked routes and their route_id map from Go backend `/api/v1/internal/routes`."""
    endpoint = backend_url.rstrip("/") + "/api/v1/internal/routes"
    req = urllib.request.Request(
        endpoint,
        headers={
            "Accept": "application/json",
            "X-Internal-API-Key": internal_api_key,
        },
        method="GET",
    )
    with urllib.request.urlopen(req, timeout=timeout_seconds) as resp:
        payload = json.loads(resp.read().decode("utf-8"))

    routes: list[RouteSpec] = []
    route_map: dict[str, int] = {}
    for item in payload.get("routes") or []:
        if not isinstance(item, dict):
            continue
        spec = RouteSpec(origin=str(item["origin"]), destination=str(item["destination"]))
        routes.append(spec)
        route_map[spec.label()] = int(item["route_id"])
    return routes, route_map
