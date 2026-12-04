"""FastAPI wrapper: ``uvicorn ml.app:app --port 8000`` (run from the repository root).

Contract: see docs in ml_integration_guide.md, section "Вариант A. Pull-интеграция".
Auth: header ``X-Internal-API-Key`` is checked when env ``INTERNAL_API_KEY`` is set.
"""
from __future__ import annotations

import hmac
import logging
import os
from contextlib import asynccontextmanager

from fastapi import FastAPI, Header, HTTPException
from pydantic import BaseModel, ConfigDict, Field

from Prices_drop_prediction.ml.predictor import Predictor, PredictionInputError

logging.basicConfig(level=os.getenv("LOG_LEVEL", "INFO"), format="%(asctime)s | %(levelname)s | %(name)s | %(message)s")
logger = logging.getLogger("ml.app")

EXPECTED_KEY = os.getenv("INTERNAL_API_KEY", "")


class HistoryItem(BaseModel):
    model_config = ConfigDict(extra="ignore")
    observed_date: str
    depart_date: str
    stops: int = 0
    price: float
    currency: str = "RUB"


class PredictRequest(BaseModel):
    model_config = ConfigDict(extra="ignore")
    route_id: int
    origin: str
    destination: str
    depart_date: str
    stops: int = 0
    price_now: float = 0
    currency: str = "RUB"
    horizon_days: int = Field(default=60, ge=1, le=365)
    effective_horizon_days: int | None = None  # informational; the service recomputes it from the dates
    observed_date: str | None = None  # optional, for reproducible calls; default = today (UTC)
    price_history: list[HistoryItem] = Field(default_factory=list)


class PredictResponse(BaseModel):
    p_drop: float
    drop_predicted: bool
    horizon_days: int            # requested by the user
    effective_horizon_days: int  # min(requested, days to departure)
    model_horizon_days: int
    model_name: str


@asynccontextmanager
async def lifespan(app: FastAPI):
    app.state.predictor = Predictor()
    yield


app = FastAPI(title="Prices drop ML service", lifespan=lifespan)


def _check_key(key: str) -> None:
    if EXPECTED_KEY and not hmac.compare_digest(key or "", EXPECTED_KEY):
        raise HTTPException(status_code=401, detail="invalid internal api key")


@app.get("/healthz")
def healthz():
    predictor: Predictor = app.state.predictor
    return {"status": "ok", "horizons": predictor.horizons}


@app.post("/predict", response_model=PredictResponse)
def predict(req: PredictRequest, x_internal_api_key: str = Header(default="")):
    _check_key(x_internal_api_key)
    try:
        return app.state.predictor.predict(req.model_dump())
    except PredictionInputError as exc:
        raise HTTPException(status_code=422, detail=str(exc)) from exc
