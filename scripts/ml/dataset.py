"""Dataset builder для прогноза спада цен на долю DROP_PCT.
"""
from __future__ import annotations

import numpy as np
import pandas as pd

DROP_PCT = 0.05
HORIZON_DAYS = 60
RUN_GAP_MINUTES = 30

FLIGHT_KEY = ["route", "depart_date", "transfers"]
TARGET = "y_drop"

NUMERIC_FEATURES = [
    "price",
    "log_price",
    "transfers",
    "duration_min",
    "distance_km",
    "days_to_departure",
    "depart_dayofweek",
    "depart_month",
    "is_weekend_departure",
    "price_per_km",
    "price_per_min",
    "observed_hour",
    "observed_dayofweek",
    "found_age_minutes",
    "n_prev_runs",
    "hours_since_prev_run",
    "prev_price",
    "price_change_prev",
    "price_vs_min_so_far",
    "price_vs_max_so_far",
    "price_vs_route_run_median",
    "price_rank_in_route_run",
]
CATEGORICAL_FEATURES = ["route"]


def load_observations(path: str) -> pd.DataFrame:
    df = pd.read_csv(path)
    df["fetched_at"] = pd.to_datetime(df["fetched_at"], utc=True, format="ISO8601")
    df["depart_date"] = pd.to_datetime(df["depart_date"])
    return df.sort_values("fetched_at").reset_index(drop=True)


def assign_run_id(fetched_at: pd.Series, gap_minutes: int = RUN_GAP_MINUTES) -> pd.Series:
    """Cluster fetch timestamps into collector runs (new run after a long gap)."""
    ts = fetched_at.sort_values()
    new_run = ts.diff() > pd.Timedelta(minutes=gap_minutes)
    run_id = new_run.cumsum()
    return run_id.reindex(fetched_at.index)


def to_flight_runs(df: pd.DataFrame) -> pd.DataFrame:
    """One row per (flight, run): cheapest offer of the run."""
    df = df.copy()
    df["run_id"] = assign_run_id(df["fetched_at"])
    df = df.sort_values(["run_id", "price"])
    agg = (
        df.groupby(FLIGHT_KEY + ["run_id"], as_index=False)
        .first()
    )
    run_time = df.groupby("run_id")["fetched_at"].min().rename("run_time")
    agg = agg.drop(columns=["fetched_at"]).merge(run_time, on="run_id")
    return agg.sort_values(FLIGHT_KEY + ["run_time"]).reset_index(drop=True)


def add_target(
    runs: pd.DataFrame,
    horizon_days: int = HORIZON_DAYS,
    drop_pct: float = DROP_PCT,
) -> pd.DataFrame:
    """Add ``y_drop``, ``min_future_price`` and ``n_future_runs`` columns."""
    runs = runs.sort_values(FLIGHT_KEY + ["run_time"]).reset_index(drop=True)
    horizon = pd.Timedelta(days=horizon_days)
    min_future = np.full(len(runs), np.nan)
    n_future = np.zeros(len(runs), dtype=int)

    for _, idx in runs.groupby(FLIGHT_KEY).indices.items():
        t = runs["run_time"].to_numpy()[idx]
        p = runs["price"].to_numpy(dtype=float)[idx]
        for i in range(len(idx)):
            mask = (t > t[i]) & (t <= t[i] + horizon)
            if mask.any():
                min_future[idx[i]] = p[mask].min()
                n_future[idx[i]] = int(mask.sum())

    runs["min_future_price"] = min_future
    runs["n_future_runs"] = n_future
    runs[TARGET] = np.where(
        n_future > 0,
        (min_future <= runs["price"].to_numpy(dtype=float) * (1.0 - drop_pct)).astype(float),
        np.nan,
    )
    return runs


def add_features(runs: pd.DataFrame) -> pd.DataFrame:
    """Add model features. Only past information of the same flight is used."""
    runs = runs.sort_values(FLIGHT_KEY + ["run_time"]).reset_index(drop=True)
    g = runs.groupby(FLIGHT_KEY)

    runs["log_price"] = np.log1p(runs["price"])
    runs["observed_dayofweek"] = runs["run_time"].dt.dayofweek
    runs["observed_hour"] = runs["run_time"].dt.hour

    runs["n_prev_runs"] = g.cumcount()
    runs["prev_price"] = g["price"].shift(1)
    runs["hours_since_prev_run"] = (
        (runs["run_time"] - g["run_time"].shift(1)).dt.total_seconds() / 3600.0
    )
    runs["price_change_prev"] = runs["price"] / runs["prev_price"] - 1.0

    prev_min = g["price"].transform(lambda s: s.shift(1).expanding().min())
    prev_max = g["price"].transform(lambda s: s.shift(1).expanding().max())
    runs["price_vs_min_so_far"] = runs["price"] / prev_min - 1.0
    runs["price_vs_max_so_far"] = runs["price"] / prev_max - 1.0

    grp = runs.groupby(["route", "run_id"])["price"]
    runs["price_vs_route_run_median"] = runs["price"] / grp.transform("median") - 1.0
    runs["price_rank_in_route_run"] = grp.rank(pct=True)

    return runs


def build_dataset(
    csv_path: str,
    horizon_days: int = HORIZON_DAYS,
    drop_pct: float = DROP_PCT,
    drop_unlabeled: bool = True,
) -> pd.DataFrame:
    
    raw = load_observations(csv_path)
    runs = to_flight_runs(raw)
    runs = add_target(runs, horizon_days=horizon_days, drop_pct=drop_pct)
    runs = add_features(runs)
    
    if drop_unlabeled:
        runs = runs[runs[TARGET].notna()].copy()
        runs[TARGET] = runs[TARGET].astype(int)
    return runs.reset_index(drop=True)