"""Training dataset: target ("price drops by >= drop_pct within horizon") + features.

Target
------
For every flight (route + depart_date + transfers) and every collector run we take the
cheapest offer. An observation at time ``t`` with price ``p`` gets

    y = 1  if a LATER run inside (t, min(t + horizon_days, end of depart_date)] has
           price <= p * (1 - drop_pct)           (delta = drop_pct * current price)
    y = 0  if there are later runs inside the window but none is cheap enough
    NaN    if there is no later run at all (right-censored, dropped for training)

Early stopping: the window ends at the departure date, so for a flight that leaves in 31 days a 60-day
horizon only looks 31 days ahead (see ``add_target``). The same cut is applied at serving time by
``ml.features.effective_horizon`` and exposed to the model as ``window_days`` / ``window_truncated``.

``until`` simulates "now": runs after that moment are invisible, which is how the
time-based split avoids using test-period prices to label training rows.
"""
from __future__ import annotations

import numpy as np
import pandas as pd

from Prices_drop_prediction.ml.features import row_features, to_frame

DROP_PCT = 0.05
HORIZON_DAYS = 60
RUN_GAP_MINUTES = 30  # fetches closer than this belong to the same collector run

FLIGHT_KEY = ["route", "depart_date", "transfers"]
TARGET = "y_drop"


def load_observations(path: str) -> pd.DataFrame:
    df = pd.read_csv(path)
    df["fetched_at"] = pd.to_datetime(df["fetched_at"], utc=True, format="ISO8601")
    df["depart_date"] = pd.to_datetime(df["depart_date"])
    return df.sort_values("fetched_at").reset_index(drop=True)


def assign_run_id(fetched_at: pd.Series, gap_minutes: int = RUN_GAP_MINUTES) -> pd.Series:
    """Cluster fetch timestamps into collector runs (new run after a long gap)."""
    ts = fetched_at.sort_values()
    run_id = (ts.diff() > pd.Timedelta(minutes=gap_minutes)).cumsum()
    return run_id.reindex(fetched_at.index)


def to_flight_runs(df: pd.DataFrame) -> pd.DataFrame:
    """One row per (flight, run): the cheapest offer of that run."""
    df = df.copy()
    df["run_id"] = assign_run_id(df["fetched_at"])
    df = df.sort_values(["run_id", "price"])
    agg = df.groupby(FLIGHT_KEY + ["run_id"], as_index=False).first()
    run_time = df.groupby("run_id")["fetched_at"].min().rename("run_time")
    agg = agg.drop(columns=["fetched_at"]).merge(run_time, on="run_id")
    return agg.sort_values(FLIGHT_KEY + ["run_time"]).reset_index(drop=True)


def add_target(runs: pd.DataFrame, horizon_days: int = HORIZON_DAYS, drop_pct: float = DROP_PCT) -> pd.DataFrame:
    runs = runs.sort_values(FLIGHT_KEY + ["run_time"]).reset_index(drop=True)
    horizon = pd.Timedelta(days=horizon_days)
    min_future = np.full(len(runs), np.nan)
    n_future = np.zeros(len(runs), dtype=int)
    run_time = runs["run_time"].to_numpy()
    price = runs["price"].to_numpy(dtype=float)
    depart_end = (runs["depart_date"] + pd.Timedelta(days=1)).dt.tz_localize("UTC").to_numpy()

    for _, idx in runs.groupby(FLIGHT_KEY).indices.items():
        t, p = run_time[idx], price[idx]
        for i in range(len(idx)):
            end = np.minimum(t[i] + horizon.to_timedelta64(), depart_end[idx[i]])
            mask = (t > t[i]) & (t <= end)
            if mask.any():
                min_future[idx[i]] = p[mask].min()
                n_future[idx[i]] = int(mask.sum())

    runs["min_future_price"] = min_future
    runs["n_future_runs"] = n_future
    runs[TARGET] = np.where(n_future > 0, (min_future <= price * (1.0 - drop_pct)).astype(float), np.nan)
    return runs


def add_features(runs: pd.DataFrame, horizon_days: int = HORIZON_DAYS) -> pd.DataFrame:
    """Feature rows built with ml.features.row_features (same code as at serving time)."""
    runs = runs.sort_values(FLIGHT_KEY + ["run_time"]).reset_index(drop=True)
    runs["obs_date"] = runs["run_time"].dt.date

    # daily history per flight: the LAST run of each day (the backend upserts one snapshot per day)
    daily = (
        runs.sort_values("run_time").groupby(FLIGHT_KEY + ["obs_date"], as_index=False).last()
        [FLIGHT_KEY + ["obs_date", "price"]]
    )
    hist = {k: list(zip(g["obs_date"], g["price"])) for k, g in daily.groupby(FLIGHT_KEY)}
    same_run = {k: g["price"].tolist() for k, g in runs.groupby(["route", "run_id"])}

    rows = []
    for r in runs.itertuples(index=False):
        rows.append(
            row_features(
                route=r.route,
                price=r.price,
                stops=r.transfers,
                depart_date=r.depart_date.date(),
                obs_date=r.obs_date,
                flight_history=hist[(r.route, r.depart_date, r.transfers)],
                same_day_route_prices=same_run[(r.route, r.run_id)],
                horizon_days=horizon_days,
            )
        )
    feats = to_frame(rows)
    return pd.concat([runs.drop(columns=[c for c in feats.columns if c in runs.columns]), feats], axis=1)


def build_dataset(
    csv_path: str,
    horizon_days: int = HORIZON_DAYS,
    drop_pct: float = DROP_PCT,
    drop_unlabeled: bool = True,
    until=None,
) -> pd.DataFrame:
    raw = load_observations(csv_path)
    if until is not None:
        raw = raw[raw["fetched_at"] <= pd.Timestamp(until)]
    runs = add_features(add_target(to_flight_runs(raw), horizon_days=horizon_days, drop_pct=drop_pct), horizon_days)
    if drop_unlabeled:
        runs = runs[runs[TARGET].notna()].copy()
        runs[TARGET] = runs[TARGET].astype(int)
    return runs.reset_index(drop=True)
