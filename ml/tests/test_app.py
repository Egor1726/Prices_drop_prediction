"""HTTP contract test (needs fastapi + httpx installed, otherwise skipped)."""
import pytest

pytest.importorskip("fastapi")
pytest.importorskip("httpx")


def test_predict_contract(monkeypatch, tmp_path):
    from fastapi.testclient import TestClient

    from ml import train_gb
    from ml.tests.test_ml import synthetic_csv

    synthetic_csv(tmp_path / "obs.csv")
    train_gb.main(["--csv", str(tmp_path / "obs.csv"), "--horizons", "7", "--log-dir", str(tmp_path / "l"),
                   "--artifact-dir", str(tmp_path / "a")])
    # no importlib.reload here: reloading ml.predictor re-creates PredictionInputError and breaks other tests
    import ml.app
    monkeypatch.setattr(ml.app, "EXPECTED_KEY", "secret-key")
    body = {"route_id": 1, "origin": "LED", "destination": "MOW", "depart_date": "2099-01-15", "stops": 0,
            "price_now": 3000, "currency": "RUB", "horizon_days": 7, "price_history": []}
    from ml.predictor import Predictor
    with TestClient(ml.app.app) as client:
        client.app.state.predictor = Predictor(tmp_path / "a")
        assert client.post("/predict", json=body).status_code == 401
        r = client.post("/predict", json=body, headers={"X-Internal-API-Key": "secret-key"})
        assert r.status_code == 200 and 0 <= r.json()["p_drop"] <= 1
        assert r.json()["effective_horizon_days"] == 7 and r.json()["horizon_days"] == 7
        # 60 requested but the flight leaves in 3 days -> window shortened to 3 days
        soon = (__import__("datetime").date.today() + __import__("datetime").timedelta(days=3)).isoformat()
        r = client.post("/predict", json={**body, "depart_date": soon, "horizon_days": 60},
                        headers={"X-Internal-API-Key": "secret-key"})
        assert r.status_code == 200 and r.json()["effective_horizon_days"] == 3 and r.json()["horizon_days"] == 60
        # a flight that already left is a 422
        assert client.post("/predict", json={**body, "depart_date": "2020-01-01"},
                           headers={"X-Internal-API-Key": "secret-key"}).status_code == 422
        assert client.post("/predict", json={**body, "price_now": 0},
                           headers={"X-Internal-API-Key": "secret-key"}).status_code == 422
        assert client.get("/healthz").json()["status"] == "ok"
