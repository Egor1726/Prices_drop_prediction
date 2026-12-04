"""Feature engineering shared by TRAINING (dataset.py) and SERVING (predictor.py).

The Go backend sends to ``POST /predict`` only: route, depart_date, stops, price_now and
``price_history`` (daily ``price_snapshot`` rows of the whole route, newest first).
Therefore the model may only use features that can be rebuilt from that payload.
(Columns like ``found_age_minutes``, ``duration_min``, ``price_per_km`` are NOT available
at serving time and are deliberately not used.)

Everything below is pure python/pandas and takes plain values, so training and serving
call exactly the same functions -> no train/serve skew.
"""
from __future__ import annotations

import math
from datetime import date
from typing import Iterable, Sequence

import numpy as np
import pandas as pd

NUMERIC_FEATURES = [
    "price",
    "log_price",
    "transfers",
    "days_to_departure",
    "depart_dayofweek",
    "depart_month",
    "is_weekend_departure",
    "observed_dayofweek",
    # history of the SAME flight (route + depart_date + stops), earlier days only
    "n_prev_days",
    "days_since_prev",
    "price_change_prev",
    "price_vs_min_so_far",
    "price_vs_max_so_far",
    # position of the price among other flights of the same route on the latest day
    "price_vs_route_median",
    # prediction window: min(model horizon, days to departure). Mirrors the label definition in dataset.py,
    # where the window is cut at the departure date ("early stopping").
    "window_days",
    "window_truncated",
]
CATEGORICAL_FEATURES = ["route"]
ALL_FEATURES = NUMERIC_FEATURES + CATEGORICAL_FEATURES

MIN_CROSS_SECTION = 5  # need at least this many same-day prices to compute the route median

# one history point: (observed_date, price)
HistPoint = tuple[date, float]


def effective_horizon(requested_days: int, days_to_departure: int) -> int:
    """Real length of the observation window: the horizon never reaches past the departure date.

    A user asking for 60 days on a flight that leaves in 31 days is observed for 31 days only.
    """
    return min(int(requested_days), int(days_to_departure))


def calendar_features(depart_date: date, obs_date: date) -> dict:
    return {
        "days_to_departure": (depart_date - obs_date).days,
        "depart_dayofweek": depart_date.weekday(),
        "depart_month": depart_date.month,
        "is_weekend_departure": int(depart_date.weekday() >= 5),
        "observed_dayofweek": obs_date.weekday(),
    }


def history_features(price: float, obs_date: date, points: Iterable[HistPoint]) -> dict:
    """Features from earlier daily prices of the same flight. Only ``date < obs_date`` is used."""
    past = sorted((d, p) for d, p in points if d < obs_date and p and p > 0)
    if not past:
        return {
            "n_prev_days": 0,
            "days_since_prev": np.nan,
            "price_change_prev": np.nan,
            "price_vs_min_so_far": np.nan,
            "price_vs_max_so_far": np.nan,
        }
    prices = [p for _, p in past]
    last_date, last_price = past[-1]
    return {
        "n_prev_days": len({d for d, _ in past}),
        "days_since_prev": (obs_date - last_date).days,
        "price_change_prev": price / last_price - 1.0,
        "price_vs_min_so_far": price / min(prices) - 1.0,
        "price_vs_max_so_far": price / max(prices) - 1.0,
    }


def cross_section_feature(price: float, same_day_prices: Sequence[float]) -> float:
    prices = [p for p in same_day_prices if p and p > 0]
    if len(prices) < MIN_CROSS_SECTION:
        return float("nan")
    return price / float(np.median(prices)) - 1.0


def row_features(
    *,
    route: str,
    price: float,
    stops: int,
    depart_date: date,
    obs_date: date,
    flight_history: Iterable[HistPoint],
    same_day_route_prices: Sequence[float],
    horizon_days: int,
) -> dict:
    """The one and only place where a feature row is assembled.

    ``horizon_days`` is the horizon of the MODEL that scores/was trained on the row (not the user's request).
    """
    row = {
        "route": route,
        "price": float(price),
        "log_price": math.log1p(float(price)),
        "transfers": int(stops),
    }
    row.update(calendar_features(depart_date, obs_date))
    dtd = row["days_to_departure"]
    row["window_days"] = max(0, effective_horizon(horizon_days, dtd))
    row["window_truncated"] = int(dtd < horizon_days)
    row.update(history_features(float(price), obs_date, flight_history))
    row["price_vs_route_median"] = cross_section_feature(float(price), same_day_route_prices)
    return row


def to_frame(rows: list[dict]) -> pd.DataFrame:
    return pd.DataFrame(rows, columns=ALL_FEATURES)
