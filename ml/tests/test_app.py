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
    monkeypatch.setenv("MODEL_DIR", str(tmp_path / "a"))
    monkeypatch.setenv("INTERNAL_API_KEY", "secret-key")

    import importlib
    import ml.predictor, ml.app
    importlib.reload(ml.predictor)
    importlib.reload(ml.app)
    body = {"route_id": 1, "origin": "LED", "destination": "MOW", "depart_date": "2099-01-15", "stops": 0,
            "price_now": 3000, "currency": "RUB", "horizon_days": 7, "price_history": []}
    from ml.predictor import Predictor
    with TestClient(ml.app.app) as client:
        client.app.state.predictor = Predictor(tmp_path / "a")
        assert client.post("/predict", json=body).status_code == 401
        r = client.post("/predict", json=body, headers={"X-Internal-API-Key": "secret-key"})
        assert r.status_code == 200 and 0 <= r.json()["p_drop"] <= 1
        assert client.post("/predict", json={**body, "price_now": 0},
                           headers={"X-Internal-API-Key": "secret-key"}).status_code == 422
        assert client.get("/healthz").json()["status"] == "ok"
