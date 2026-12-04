"""Run from the repository root: python -m pytest ml/tests"""
from __future__ import annotations

import tempfile
from datetime import date
from pathlib import Path

import numpy as np
import pandas as pd
import pytest

from ml import train_gb
from ml.dataset import TARGET, add_target, assign_run_id, build_dataset, to_flight_runs
from ml.features import ALL_FEATURES, effective_horizon, history_features, row_features
from ml.predictor import LoadedModel, PredictionInputError, Predictor


def synthetic_csv(path: Path) -> None:
    """Two routes, 12 flights each, 3 collector runs on different days; some prices drop by 10%."""
    rng = np.random.default_rng(0)
    rows = []
    for run, (ts, day) in enumerate([("2026-11-28T10:00:00+00:00", 0), ("2026-11-30T10:00:00+00:00", 2),
                                     ("2026-12-02T10:00:00+00:00", 4)]):
        for route, base in (("LED-MOW", 3000), ("MOW-AER", 7000)):
            for k in range(12):
                dep = pd.Timestamp("2026-12-10") + pd.Timedelta(days=k)
                price = base * (1 + 0.05 * k % 3) * (0.9 if (run > 0 and k % 3 == 0) else 1) + rng.integers(0, 50)
                rows.append({"fetched_at": ts, "origin": route[:3], "destination": route[-3:], "route": route,
                             "depart_date": dep.date().isoformat(), "transfers": 0, "price": float(price)})
    pd.DataFrame(rows).to_csv(path, index=False)


def test_history_features_use_only_past():
    d = date(2026, 12, 3)
    f = history_features(100.0, d, [(date(2026, 12, 1), 200.0), (date(2026, 12, 2), 125.0), (d, 999.0)])
    assert f["n_prev_days"] == 2 and f["days_since_prev"] == 1
    assert abs(f["price_change_prev"] - (100 / 125 - 1)) < 1e-9
    assert abs(f["price_vs_min_so_far"] - (100 / 125 - 1)) < 1e-9
    assert history_features(100.0, d, [])["n_prev_days"] == 0


def test_target_definition():
    with tempfile.TemporaryDirectory() as tmp:
        csv = Path(tmp) / "obs.csv"
        synthetic_csv(csv)
        ds = build_dataset(str(csv), horizon_days=60, drop_pct=0.05)
        assert set(ds[TARGET].unique()) == {0, 1}
        assert set(ALL_FEATURES) <= set(ds.columns)
        # horizon shorter than the gap between runs -> nothing can be labelled
        assert len(build_dataset(str(csv), horizon_days=1, drop_pct=0.05)) == 0
        # last run has no future -> never labelled
        assert ds["run_time"].max() < pd.Timestamp("2026-12-02T10:00:00+00:00")


def test_train_then_predict_roundtrip():
    with tempfile.TemporaryDirectory() as tmp:
        tmp = Path(tmp)
        synthetic_csv(tmp / "obs.csv")
        rc = train_gb.main(["--csv", str(tmp / "obs.csv"), "--horizons", "7,30", "--log-dir", str(tmp / "logs"),
                            "--artifact-dir", str(tmp / "art")])
        assert rc == 0
        assert (tmp / "logs" / "runs.jsonl").is_file() and (tmp / "art" / "registry.json").is_file()

        pred = Predictor(tmp / "art")
        assert pred.horizons == [7, 30]
        payload = {
            "route_id": 1, "origin": "LED", "destination": "MOW", "depart_date": "2026-12-15", "stops": 0,
            "price_now": 3000.0, "currency": "RUB", "horizon_days": 14, "observed_date": "2026-12-03",
            "price_history": [{"observed_date": "2026-12-02", "depart_date": "2026-12-15", "stops": 0,
                               "price": 3300.0, "currency": "RUB"}] +
                             [{"observed_date": "2026-12-02", "depart_date": f"2026-12-{10 + i}", "stops": 0,
                               "price": 3000.0 + 10 * i, "currency": "RUB"} for i in range(8)],
        }
        out = pred.predict(payload)
        assert 0.0 <= out["p_drop"] <= 1.0
        assert out["horizon_days"] == 14 and out["model_horizon_days"] in (7, 30)
        assert out["drop_predicted"] == (out["p_drop"] >= 0.5)
        # unknown route and empty history must still be scored
        out2 = pred.predict({**payload, "origin": "SVX", "destination": "OVB", "price_history": []})
        assert 0.0 <= out2["p_drop"] <= 1.0
        # horizon routing
        assert pred.pick_model(5).horizon_days == 7 and pred.pick_model(100).horizon_days == 30
        assert out["effective_horizon_days"] == 12  # 14 requested, flight leaves in 12 days
        # a flight that already departed (or leaves today) cannot be scored
        # invalid input
        for bad in ({**payload, "price_now": 0}, {**payload, "depart_date": "nope"}, {**payload, "origin": ""},
                    {**payload, "depart_date": "2026-12-01"}, {**payload, "depart_date": "2026-12-03"}):
            with pytest.raises(PredictionInputError):
                pred.predict(bad)

        # early stopping: horizon 60 but only 10 days left -> effective 10, nearest model of (7, 30) is 7
        short = pred.predict({**payload, "depart_date": "2026-12-13", "horizon_days": 60})
        assert short["horizon_days"] == 60 and short["effective_horizon_days"] == 10
        assert short["model_horizon_days"] == 7
        # plenty of time left -> the window is not shortened
        far = pred.predict({**payload, "depart_date": "2027-03-01", "horizon_days": 30})
        assert far["effective_horizon_days"] == 30 and far["model_horizon_days"] == 30


def _fake_predictor(horizons=(7, 14, 30, 60)) -> Predictor:
    p = object.__new__(Predictor)
    p.models = {h: LoadedModel(horizon_days=h, model_name=f"gb-{h}d", threshold=0.5, pipeline=None) for h in horizons}
    return p


def test_effective_horizon_and_model_switching():
    assert effective_horizon(60, 31) == 31 and effective_horizon(7, 31) == 7 and effective_horizon(14, 14) == 14
    p = _fake_predictor()
    # the alert scenario: 11 days to departure -> 14d model, one day later (10 days) -> 7d model
    assert p.pick_model(effective_horizon(14, 11)).horizon_days == 14
    assert p.pick_model(effective_horizon(14, 10)).horizon_days == 7
    # requested 60 on a flight 31 days away behaves like a 31-day window -> the 30d model
    assert p.pick_model(effective_horizon(60, 31)).horizon_days == 30
    assert p.pick_model(effective_horizon(60, 90)).horizon_days == 60


def test_window_features_mirror_early_stopping():
    kw = dict(route="LED-MOW", price=3000.0, stops=0, flight_history=[], same_day_route_prices=[])
    far = row_features(depart_date=date(2027, 3, 1), obs_date=date(2026, 12, 3), horizon_days=30, **kw)
    assert far["window_days"] == 30 and far["window_truncated"] == 0
    near = row_features(depart_date=date(2026, 12, 13), obs_date=date(2026, 12, 3), horizon_days=30, **kw)
    assert near["window_days"] == 10 and near["window_truncated"] == 1


def test_target_window_stops_at_departure():
    """A price drop AFTER the flight left must not count, even if it is inside the horizon."""
    rows = [
        # flight departs 2026-12-04; price stays flat until departure, a "drop" only exists after it
        ("2026-12-01T10:00:00+00:00", 100.0), ("2026-12-03T10:00:00+00:00", 100.0),
        ("2026-12-10T10:00:00+00:00", 50.0),
    ]
    with tempfile.TemporaryDirectory() as tmp:
        csv = Path(tmp) / "obs.csv"
        pd.DataFrame([{"fetched_at": ts, "route": "LED-MOW", "depart_date": "2026-12-04", "transfers": 0,
                       "price": price} for ts, price in rows]).to_csv(csv, index=False)
        ds = build_dataset(str(csv), horizon_days=60, drop_pct=0.05)
        first = ds[ds["run_time"] == pd.Timestamp("2026-12-01T10:00:00+00:00")].iloc[0]
        assert first[TARGET] == 0  # without the cut at the departure date this would be 1
        assert first["window_days"] == 3 and first["window_truncated"] == 1
