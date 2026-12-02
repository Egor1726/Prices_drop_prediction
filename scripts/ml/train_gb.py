"""Градиентный бустинг для предсказания

Использование (из папочки ``scripts/``):

    python -m ml.train_gb --csv data/observations.csv --horizon-days 60 --drop-pct 0.05

Accuracy logging:
----------------
* console + ml/logs/train_gb.log  - читаемый лог
* ml/logs/runs.jsonl             - один JSON line за тренировочный рпогон (параметры + метрики)
* ml/logs/stage_accuracy_<ts>.csv - train/validation accuracy после каждого boosting stage
* ml/artifacts/gb_model_<ts>.joblib and gb_model_latest.joblib
"""
from __future__ import annotations

import argparse
import json
import logging
import sys
from datetime import datetime, timezone
from pathlib import Path

import joblib
import numpy as np
import pandas as pd
from sklearn.compose import ColumnTransformer
from sklearn.ensemble import GradientBoostingClassifier
from sklearn.impute import SimpleImputer
from sklearn.metrics import (
    accuracy_score,
    balanced_accuracy_score,
    confusion_matrix,
    f1_score,
    precision_score,
    recall_score,
    roc_auc_score,
)
from sklearn.model_selection import StratifiedGroupKFold
from sklearn.pipeline import Pipeline
from sklearn.preprocessing import OneHotEncoder

from ml.dataset import (
    CATEGORICAL_FEATURES,
    DROP_PCT,
    FLIGHT_KEY,
    HORIZON_DAYS,
    NUMERIC_FEATURES,
    TARGET,
    build_dataset,
)

ML_DIR = Path(__file__).resolve().parent
LOG_DIR = ML_DIR / "logs"
ARTIFACT_DIR = ML_DIR / "artifacts"

logger = logging.getLogger("train_gb")


def setup_logging(log_dir: Path) -> None:
    log_dir.mkdir(parents=True, exist_ok=True)
    fmt = logging.Formatter("%(asctime)s | %(levelname)s | %(message)s")
    logger.setLevel(logging.INFO)
    logger.handlers.clear()
    for h in (logging.StreamHandler(sys.stdout), logging.FileHandler(log_dir / "train_gb.log", encoding="utf-8")):
        h.setFormatter(fmt)
        logger.addHandler(h)


def make_preprocessor() -> ColumnTransformer:
    return ColumnTransformer(
        [
            ("num", SimpleImputer(strategy="median", keep_empty_features=True), NUMERIC_FEATURES),
            ("cat", OneHotEncoder(handle_unknown="ignore", sparse_output=False), CATEGORICAL_FEATURES),
        ]
    )


def make_model(args: argparse.Namespace) -> GradientBoostingClassifier:
    return GradientBoostingClassifier(
        n_estimators=args.n_estimators,
        learning_rate=args.learning_rate,
        max_depth=args.max_depth,
        subsample=args.subsample,
        min_samples_leaf=args.min_samples_leaf,
        random_state=args.seed,
    )


def compute_metrics(y_true, y_pred, y_proba) -> dict:
    m = {
        "accuracy": accuracy_score(y_true, y_pred),
        "balanced_accuracy": balanced_accuracy_score(y_true, y_pred),
        "precision": precision_score(y_true, y_pred, zero_division=0),
        "recall": recall_score(y_true, y_pred, zero_division=0),
        "f1": f1_score(y_true, y_pred, zero_division=0),
        "majority_baseline_accuracy": max(np.mean(y_true), 1 - np.mean(y_true)),
    }
    m["roc_auc"] = roc_auc_score(y_true, y_proba) if len(np.unique(y_true)) == 2 else float("nan")
    tn, fp, fn, tp = confusion_matrix(y_true, y_pred, labels=[0, 1]).ravel()
    m.update({"tn": int(tn), "fp": int(fp), "fn": int(fn), "tp": int(tp)})
    return {k: (float(v) if isinstance(v, (float, np.floating)) else v) for k, v in m.items()}


def fmt(m: dict) -> str:
    return (
        f"acc={m['accuracy']:.3f} (majority={m['majority_baseline_accuracy']:.3f}) "
        f"bal_acc={m['balanced_accuracy']:.3f} prec={m['precision']:.3f} "
        f"rec={m['recall']:.3f} f1={m['f1']:.3f} auc={m['roc_auc']:.3f} "
        f"[tn={m['tn']} fp={m['fp']} fn={m['fn']} tp={m['tp']}]"
    )


def fit_with_stage_logging(args, X_tr, y_tr, X_va, y_va):
    """Fit one model, return (pipeline, per-stage accuracy frame)."""
    pre = make_preprocessor()
    clf = make_model(args)
    Xt_tr = pre.fit_transform(X_tr)
    clf.fit(Xt_tr, y_tr)
    pipe = Pipeline([("pre", pre), ("gb", clf)])

    Xt_va = pre.transform(X_va)
    rows = []
    for i, (p_tr, p_va) in enumerate(zip(clf.staged_predict(Xt_tr), clf.staged_predict(Xt_va)), start=1):
        rows.append(
            {
                "stage": i,
                "train_accuracy": accuracy_score(y_tr, p_tr),
                "val_accuracy": accuracy_score(y_va, p_va),
            }
        )
    return pipe, pd.DataFrame(rows)


def cross_validate(args, data: pd.DataFrame) -> list[dict]:
    """Group CV: all observations of one flight stay in the same fold (no leakage)."""
    groups = data[FLIGHT_KEY].astype(str).agg("|".join, axis=1)
    X, y = data[NUMERIC_FEATURES + CATEGORICAL_FEATURES], data[TARGET]
    n_splits = min(args.cv_folds, int(y.value_counts().min()), groups.nunique())
    if n_splits < 2:
        logger.warning("Not enough samples of the minority class for CV - skipping.")
        return []
    cv = StratifiedGroupKFold(n_splits=n_splits, shuffle=True, random_state=args.seed)
    results = []
    for fold, (tr, va) in enumerate(cv.split(X, y, groups), start=1):
        pipe, stages = fit_with_stage_logging(args, X.iloc[tr], y.iloc[tr], X.iloc[va], y.iloc[va])
        proba = pipe.predict_proba(X.iloc[va])[:, 1]
        pred = (proba >= args.threshold).astype(int)
        m = compute_metrics(y.iloc[va], pred, proba)
        m.update({"fold": fold, "n_train": len(tr), "n_val": len(va), "best_val_stage": int(stages["val_accuracy"].idxmax()) + 1})
        logger.info("CV fold %d/%d | n_train=%d n_val=%d | %s", fold, n_splits, len(tr), len(va), fmt(m))
        results.append(m)
    keys = ["accuracy", "balanced_accuracy", "precision", "recall", "f1", "roc_auc", "majority_baseline_accuracy"]
    summary = {k: float(np.nanmean([r[k] for r in results])) for k in keys}
    logger.info("CV mean | " + " ".join(f"{k}={v:.3f}" for k, v in summary.items()))
    return results


def main(argv=None) -> int:
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("--csv", default="data/observations.csv")
    p.add_argument("--horizon-days", type=int, default=HORIZON_DAYS)
    p.add_argument("--drop-pct", type=float, default=DROP_PCT, help="0.05 = 5%% of current price")
    p.add_argument("--test-size", type=float, default=0.25, help="share of flights held out for the final test")
    p.add_argument("--cv-folds", type=int, default=5)
    p.add_argument("--threshold", type=float, default=0.5)
    p.add_argument("--n-estimators", type=int, default=200)
    p.add_argument("--learning-rate", type=float, default=0.05)
    p.add_argument("--max-depth", type=int, default=3)
    p.add_argument("--subsample", type=float, default=0.8)
    p.add_argument("--min-samples-leaf", type=int, default=3)
    p.add_argument("--seed", type=int, default=42)
    p.add_argument("--log-dir", default=str(LOG_DIR))
    p.add_argument("--artifact-dir", default=str(ARTIFACT_DIR))
    args = p.parse_args(argv)

    log_dir, art_dir = Path(args.log_dir), Path(args.artifact_dir)
    setup_logging(log_dir)
    art_dir.mkdir(parents=True, exist_ok=True)
    ts = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")

    data = build_dataset(args.csv, horizon_days=args.horizon_days, drop_pct=args.drop_pct)
    pos = int(data[TARGET].sum())
    logger.info(
        "Dataset: %d labelled rows, %d flights, positives=%d (%.1f%%), horizon=%dd, drop>=%.1f%%",
        len(data), data.groupby(FLIGHT_KEY).ngroups, pos, 100 * pos / max(len(data), 1),
        args.horizon_days, 100 * args.drop_pct,
    )
    if data[TARGET].nunique() < 2:
        logger.error("Only one class in the target - collect more data before training.")
        return 1

    cv_results = cross_validate(args, data)

    groups = data[FLIGHT_KEY].astype(str).agg("|".join, axis=1)
    X, y = data[NUMERIC_FEATURES + CATEGORICAL_FEATURES], data[TARGET]
    k = max(2, round(1 / args.test_size))
    cv = StratifiedGroupKFold(n_splits=k, shuffle=True, random_state=args.seed)
    tr, te = next(cv.split(X, y, groups))
    pipe, stages = fit_with_stage_logging(args, X.iloc[tr], y.iloc[tr], X.iloc[te], y.iloc[te])
    for _, r in stages.iloc[:: max(1, len(stages) // 10)].iterrows():
        logger.info("stage %3d | train_acc=%.3f | test_acc=%.3f", r["stage"], r["train_accuracy"], r["val_accuracy"])

    proba_tr = pipe.predict_proba(X.iloc[tr])[:, 1]
    proba_te = pipe.predict_proba(X.iloc[te])[:, 1]
    m_tr = compute_metrics(y.iloc[tr], (proba_tr >= args.threshold).astype(int), proba_tr)
    m_te = compute_metrics(y.iloc[te], (proba_te >= args.threshold).astype(int), proba_te)
    logger.info("TRAIN | n=%d | %s", len(tr), fmt(m_tr))
    logger.info("TEST  | n=%d | %s", len(te), fmt(m_te))

    names = pipe.named_steps["pre"].get_feature_names_out()
    imp = pd.Series(pipe.named_steps["gb"].feature_importances_, index=names).sort_values(ascending=False)
    logger.info("Top features: %s", ", ".join(f"{n}={v:.3f}" for n, v in imp.head(8).items()))

    stages.to_csv(log_dir / f"stage_accuracy_{ts}.csv", index=False)
    record = {
        "timestamp": ts,
        "params": {k: v for k, v in vars(args).items() if k not in ("log_dir", "artifact_dir")},
        "n_rows": len(data), "n_positive": pos,
        "cv": cv_results, "train": m_tr, "test": m_te,
        "feature_importance": imp.head(15).round(5).to_dict(),
    }
    with open(log_dir / "runs.jsonl", "a", encoding="utf-8") as f:
        f.write(json.dumps(record, ensure_ascii=False) + "\n")

    final_pipe, _ = fit_with_stage_logging(args, X, y, X, y)
    bundle = {
        "pipeline": final_pipe,
        "numeric_features": NUMERIC_FEATURES,
        "categorical_features": CATEGORICAL_FEATURES,
        "horizon_days": args.horizon_days,
        "drop_pct": args.drop_pct,
        "threshold": args.threshold,
        "trained_at": ts,
    }
    joblib.dump(bundle, art_dir / f"gb_model_{ts}.joblib")
    joblib.dump(bundle, art_dir / "gb_model_latest.joblib")
    logger.info("Saved model to %s", art_dir / f"gb_model_{ts}.joblib")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())