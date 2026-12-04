"""Framework-free inference logic (the FastAPI layer in app.py is a thin wrapper around it).

Input = the JSON that the Go backend sends to ``POST /predict`` (see backend/internal/ml/client.go).
Output = ``{p_drop, drop_predicted, horizon_days, effective_horizon_days, model_horizon_days, model_name}``.

Early stopping: the observation window cannot extend past the departure date, so the model is chosen for
``effective_horizon_days = min(horizon_days, days_to_departure)`` (nearest trained horizon, ties -> shorter).
"""
from __future__ import annotations

import json
import logging
import os
from dataclasses import dataclass
from datetime import date, datetime, timezone
from pathlib import Path
from typing import Any

import joblib
import numpy as np

from Prices_drop_prediction.ml.features import effective_horizon, row_features, to_frame

logger = logging.getLogger("ml.predictor")

DEFAULT_MODEL_DIR = Path(os.getenv("MODEL_DIR", Path(__file__).resolve().parent / "artifacts"))


class PredictionInputError(ValueError):
    """The request cannot be scored (-> HTTP 422)."""


@dataclass
class LoadedModel:
    horizon_days: int
    model_name: str
    threshold: float
    pipeline: Any


def _parse_date(value: Any, field: str) -> date:
    try:
        return date.fromisoformat(str(value)[:10])
    except ValueError as exc:
        raise PredictionInputError(f"{field} must be YYYY-MM-DD, got {value!r}") from exc


class Predictor:
    def __init__(self, model_dir: str | Path | None = None):
        self.model_dir = Path(model_dir) if model_dir else DEFAULT_MODEL_DIR
        registry_path = self.model_dir / "registry.json"
        if not registry_path.is_file():
            raise FileNotFoundError(
                f"{registry_path} not found - train models first: python -m ml.train_gb (see ml/README.md)")
        registry = json.loads(registry_path.read_text(encoding="utf-8"))
        self.models: dict[int, LoadedModel] = {}
        for entry in registry["models"]:
            bundle = joblib.load(self.model_dir / entry["file"])
            self.models[int(entry["horizon_days"])] = LoadedModel(
                horizon_days=int(entry["horizon_days"]),
                model_name=entry["model_name"],
                threshold=float(entry.get("threshold", 0.5)),
                pipeline=bundle["pipeline"],
            )
        if not self.models:
            raise ValueError("registry.json has no models")
        logger.info("Loaded models for horizons %s from %s", sorted(self.models), self.model_dir)

    @property
    def horizons(self) -> list[int]:
        return sorted(self.models)

    def pick_model(self, horizon_days: int) -> LoadedModel:
        """Exact horizon if trained, otherwise the nearest one (ties -> shorter horizon).

        e.g. with models 7/14/30/60: 11 days left -> 14d model, 10 days left -> 7d model.
        """
        best = min(self.models, key=lambda h: (abs(h - horizon_days), h))
        return self.models[best]

    def predict(self, payload: dict, today: date | None = None) -> dict:
        origin = str(payload.get("origin", "")).strip().upper()
        destination = str(payload.get("destination", "")).strip().upper()
        if not origin or not destination:
            raise PredictionInputError("origin and destination are required")
        try:
            price_now = float(payload.get("price_now") or 0)
            stops = int(payload.get("stops") or 0)
            horizon = int(payload.get("horizon_days") or 60)
        except (TypeError, ValueError) as exc:
            raise PredictionInputError(f"invalid numeric field: {exc}") from exc
        if price_now <= 0:
            raise PredictionInputError("price_now must be > 0 (no current price for this route yet)")
        if not 1 <= horizon <= 365:
            raise PredictionInputError("horizon_days must be within 1..365")

        depart_date = _parse_date(payload.get("depart_date"), "depart_date")
        obs_date = (
            _parse_date(payload["observed_date"], "observed_date") if payload.get("observed_date")
            else (today or datetime.now(timezone.utc).date())
        )
        days_to_departure = (depart_date - obs_date).days
        if days_to_departure < 1:
            raise PredictionInputError(
                f"depart_date {depart_date} must be after the observation date {obs_date} (flight already departed or leaves today)")
        # early stopping: never look past the departure date; the model is chosen for the REAL window
        effective = effective_horizon(horizon, days_to_departure)
        model = self.pick_model(effective)

        currency = str(payload.get("currency") or "RUB").upper()
        flight_history, all_points = [], []
        for h in payload.get("price_history") or []:
            if str(h.get("currency") or currency).upper() != currency:
                continue
            price = float(h.get("price") or 0)
            if price <= 0:
                continue
            h_obs = _parse_date(h.get("observed_date"), "price_history.observed_date")
            all_points.append((h_obs, price))
            if _parse_date(h.get("depart_date"), "price_history.depart_date") == depart_date \
                    and int(h.get("stops") or 0) == stops:
                flight_history.append((h_obs, price))

        # cross-section: all route prices of the newest day present in the history
        latest_day = max((d for d, _ in all_points), default=None)
        same_day = [p for d, p in all_points if d == latest_day]

        row = row_features(
            route=f"{origin}-{destination}", price=price_now, stops=stops, depart_date=depart_date,
            obs_date=obs_date, flight_history=flight_history, same_day_route_prices=same_day,
            horizon_days=model.horizon_days,
        )
        p = float(np.clip(model.pipeline.predict_proba(to_frame([row]))[0, 1], 0.0, 1.0))
        p = round(p, 4)
        return {
            "p_drop": p,
            "drop_predicted": p >= model.threshold,
            "horizon_days": horizon,                      # what the backend asked for
            "effective_horizon_days": effective,          # min(horizon, days to departure)
            "model_horizon_days": model.horizon_days,     # horizon of the model that answered
            "model_name": model.model_name,
        }
