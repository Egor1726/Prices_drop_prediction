"""Train gradient boosting models ("will the price drop by >= drop_pct within N days").

Run from the repository root:

    python -m ml.train_gb --csv scripts/data/observations.csv --horizons 7,14,30,60

One model per horizon is written to ``ml/artifacts`` together with ``registry.json``,
which is what the inference service (``ml/app.py``) loads.

Accuracy logging
----------------
* console + ``ml/logs/train_gb.log``      human readable log
* ``ml/logs/runs.jsonl``                  one JSON line per (run, horizon): params + metrics
* ``ml/logs/stage_accuracy_<h>d_<ts>.csv``  train/test accuracy after every boosting stage

Split strategy (``--split auto``)
---------------------------------
* ``time``  - used when >= 2 collector runs carry labels: the last labelled run is the test
              set, training labels are computed only from runs up to that moment.
* ``group`` - fallback: hold out whole flights (all rows of a flight on one side).
              Used while the history is too short for a real time split.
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
    accuracy_score, balanced_accuracy_score, confusion_matrix, f1_score,
    precision_score, recall_score, roc_auc_score,
)
from sklearn.model_selection import StratifiedGroupKFold
from sklearn.pipeline import Pipeline
from sklearn.preprocessing import OneHotEncoder

from ml.dataset import DROP_PCT, FLIGHT_KEY, HORIZON_DAYS, TARGET, build_dataset
from ml.features import ALL_FEATURES, CATEGORICAL_FEATURES, NUMERIC_FEATURES

ML_DIR = Path(__file__).resolve().parent
LOG_DIR = ML_DIR / "logs"
ARTIFACT_DIR = ML_DIR / "artifacts"
MIN_TEST_ROWS = 10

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


def make_model(args) -> GradientBoostingClassifier:
    return GradientBoostingClassifier(
        n_estimators=args.n_estimators, learning_rate=args.learning_rate, max_depth=args.max_depth,
        subsample=args.subsample, min_samples_leaf=args.min_samples_leaf, random_state=args.seed,
    )


def compute_metrics(y_true, y_pred, y_proba) -> dict:
    y_true = np.asarray(y_true)
    m = {
        "accuracy": accuracy_score(y_true, y_pred),
        "balanced_accuracy": balanced_accuracy_score(y_true, y_pred),
        "precision": precision_score(y_true, y_pred, zero_division=0),
        "recall": recall_score(y_true, y_pred, zero_division=0),
        "f1": f1_score(y_true, y_pred, zero_division=0),
        "majority_baseline_accuracy": max(y_true.mean(), 1 - y_true.mean()),
        "roc_auc": roc_auc_score(y_true, y_proba) if len(np.unique(y_true)) == 2 else float("nan"),
    }
    tn, fp, fn, tp = confusion_matrix(y_true, y_pred, labels=[0, 1]).ravel()
    m.update({"tn": int(tn), "fp": int(fp), "fn": int(fn), "tp": int(tp)})
    return {k: (float(v) if isinstance(v, (float, np.floating)) else v) for k, v in m.items()}


def fmt(m: dict) -> str:
    return (
        f"acc={m['accuracy']:.3f} (majority={m['majority_baseline_accuracy']:.3f}) "
        f"bal_acc={m['balanced_accuracy']:.3f} prec={m['precision']:.3f} rec={m['recall']:.3f} "
        f"f1={m['f1']:.3f} auc={m['roc_auc']:.3f} [tn={m['tn']} fp={m['fp']} fn={m['fn']} tp={m['tp']}]"
    )


def fit_with_stage_logging(args, X_tr, y_tr, X_va, y_va):
    pre, clf = make_preprocessor(), make_model(args)
    Xt_tr = pre.fit_transform(X_tr)
    clf.fit(Xt_tr, y_tr)
    Xt_va = pre.transform(X_va)
    rows = [
        {"stage": i, "train_accuracy": accuracy_score(y_tr, a), "test_accuracy": accuracy_score(y_va, b)}
        for i, (a, b) in enumerate(zip(clf.staged_predict(Xt_tr), clf.staged_predict(Xt_va)), start=1)
    ]
    return Pipeline([("pre", pre), ("gb", clf)]), pd.DataFrame(rows)


def group_ids(df: pd.DataFrame) -> pd.Series:
    return df[FLIGHT_KEY].astype(str).agg("|".join, axis=1)


def group_cv(args, data: pd.DataFrame) -> list[dict]:
    X, y, groups = data[ALL_FEATURES], data[TARGET], group_ids(data)
    n_splits = min(args.cv_folds, int(y.value_counts().min()), groups.nunique())
    if n_splits < 2:
        logger.warning("Too few minority samples for CV - skipped.")
        return []
    cv = StratifiedGroupKFold(n_splits=n_splits, shuffle=True, random_state=args.seed)
    out = []
    for fold, (tr, va) in enumerate(cv.split(X, y, groups), start=1):
        pipe, _ = fit_with_stage_logging(args, X.iloc[tr], y.iloc[tr], X.iloc[va], y.iloc[va])
        proba = pipe.predict_proba(X.iloc[va])[:, 1]
        m = compute_metrics(y.iloc[va], (proba >= args.threshold).astype(int), proba)
        m.update({"fold": fold, "n_train": len(tr), "n_val": len(va)})
        logger.info("  CV fold %d/%d | n_train=%d n_val=%d | %s", fold, n_splits, len(tr), len(va), fmt(m))
        out.append(m)
    keys = ["accuracy", "balanced_accuracy", "precision", "recall", "f1", "roc_auc", "majority_baseline_accuracy"]
    logger.info("  CV mean | " + " ".join(f"{k}={np.nanmean([r[k] for r in out]):.3f}" for k in keys))
    return out


def make_split(args, csv_path: str, horizon: int, full: pd.DataFrame):
    """Return (train_df, test_df, split_name)."""
    run_times = sorted(full["run_time"].unique())
    if args.split in ("auto", "time") and len(run_times) >= 2:
        T = pd.Timestamp(run_times[-1])
        train = build_dataset(csv_path, horizon, args.drop_pct, until=T)
        train = train[train["run_time"] < T]
        test = full[full["run_time"] == T]
        if len(test) >= MIN_TEST_ROWS and train[TARGET].nunique() == 2 and test[TARGET].nunique() == 2:
            return train, test, "time"
        logger.warning("Time split not usable (train=%d, test=%d rows) - falling back.", len(train), len(test))
    if args.split == "time":
        raise SystemExit("--split time requested but the data has too few labelled runs")
    if len(run_times) < 2:
        logger.warning(
            "Only %d labelled collector run(s): a time-based split is impossible, using a flight-grouped split. "
            "Metrics are optimistic - collect more runs.", len(run_times))
    k = max(2, round(1 / args.test_size))
    tr, te = next(StratifiedGroupKFold(n_splits=k, shuffle=True, random_state=args.seed)
                  .split(full, full[TARGET], group_ids(full)))
    return full.iloc[tr], full.iloc[te], "group"


def train_one_horizon(args, horizon: int, ts: str, log_dir: Path, art_dir: Path, prev_labels) -> tuple[dict, pd.Series]:
    logger.info("=" * 20 + f" horizon = {horizon} days, drop >= {args.drop_pct:.1%} " + "=" * 20)
    full = build_dataset(args.csv, horizon, args.drop_pct)
    pos = int(full[TARGET].sum())
    logger.info("Dataset: %d labelled rows, %d flights, positives=%d (%.1f%%)",
                len(full), full.groupby(FLIGHT_KEY).ngroups, pos, 100 * pos / max(len(full), 1))
    if full[TARGET].nunique() < 2:
        raise SystemExit("Only one class in the target - collect more data before training.")
    labels = full.set_index(FLIGHT_KEY + ["run_id"])[TARGET]
    if prev_labels is not None and labels.equals(prev_labels):
        logger.warning("Labels are identical to the previous horizon: the collected history is shorter than "
                       "%d days, so horizons cannot be told apart yet.", horizon)

    cv = group_cv(args, full)
    train, test, split = make_split(args, args.csv, horizon, full)
    pipe, stages = fit_with_stage_logging(args, train[ALL_FEATURES], train[TARGET], test[ALL_FEATURES], test[TARGET])
    step = max(1, len(stages) // 10)
    for _, r in stages.iloc[::step].iterrows():
        logger.info("  stage %3d | train_acc=%.3f | test_acc=%.3f", r["stage"], r["train_accuracy"], r["test_accuracy"])

    p_tr, p_te = pipe.predict_proba(train[ALL_FEATURES])[:, 1], pipe.predict_proba(test[ALL_FEATURES])[:, 1]
    m_tr = compute_metrics(train[TARGET], (p_tr >= args.threshold).astype(int), p_tr)
    m_te = compute_metrics(test[TARGET], (p_te >= args.threshold).astype(int), p_te)
    logger.info("TRAIN (%s split) | n=%d | %s", split, len(train), fmt(m_tr))
    logger.info("TEST  (%s split) | n=%d | %s", split, len(test), fmt(m_te))

    names = pipe.named_steps["pre"].get_feature_names_out()
    imp = pd.Series(pipe.named_steps["gb"].feature_importances_, index=names).sort_values(ascending=False)
    logger.info("Top features: %s", ", ".join(f"{n}={v:.3f}" for n, v in imp.head(8).items()))

    stages.to_csv(log_dir / f"stage_accuracy_{horizon}d_{ts}.csv", index=False)
    with open(log_dir / "runs.jsonl", "a", encoding="utf-8") as f:
        f.write(json.dumps({
            "timestamp": ts, "horizon_days": horizon, "split": split,
            "params": {k: v for k, v in vars(args).items() if k not in ("log_dir", "artifact_dir")},
            "n_rows": len(full), "n_positive": pos, "cv_group": cv, "train": m_tr, "test": m_te,
            "feature_importance": imp.head(15).round(5).to_dict(),
        }, ensure_ascii=False) + "\n")

    # production model: refit on ALL labelled rows
    final, _ = fit_with_stage_logging(args, full[ALL_FEATURES], full[TARGET], full[ALL_FEATURES], full[TARGET])
    fname = f"gb_{horizon}d.joblib"
    joblib.dump({
        "pipeline": final, "features": ALL_FEATURES, "horizon_days": horizon, "drop_pct": args.drop_pct,
        "threshold": args.threshold, "trained_at": ts,
    }, art_dir / fname)
    entry = {
        "horizon_days": horizon, "file": fname, "model_name": f"gb-{horizon}d-{ts[:8]}",
        "drop_pct": args.drop_pct, "threshold": args.threshold, "split": split,
        "n_rows": len(full), "test_accuracy": m_te["accuracy"], "test_majority_baseline": m_te["majority_baseline_accuracy"],
    }
    return entry, labels


def main(argv=None) -> int:
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("--csv", default="scripts/data/observations.csv")
    p.add_argument("--horizons", default="7,14,30,60", help="comma separated horizon_days, one model each")
    p.add_argument("--drop-pct", type=float, default=DROP_PCT, help="0.05 = 5%% of the current price")
    p.add_argument("--split", choices=["auto", "time", "group"], default="auto")
    p.add_argument("--test-size", type=float, default=0.25)
    p.add_argument("--cv-folds", type=int, default=5)
    p.add_argument("--threshold", type=float, default=0.5)
    p.add_argument("--n-estimators", type=int, default=100)
    p.add_argument("--learning-rate", type=float, default=0.05)
    p.add_argument("--max-depth", type=int, default=2)
    p.add_argument("--subsample", type=float, default=0.8)
    p.add_argument("--min-samples-leaf", type=int, default=5)
    p.add_argument("--seed", type=int, default=42)
    p.add_argument("--log-dir", default=str(LOG_DIR))
    p.add_argument("--artifact-dir", default=str(ARTIFACT_DIR))
    args = p.parse_args(argv)

    log_dir, art_dir = Path(args.log_dir), Path(args.artifact_dir)
    setup_logging(log_dir)
    art_dir.mkdir(parents=True, exist_ok=True)
    ts = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    horizons = sorted({int(h) for h in args.horizons.split(",") if h.strip()})
    if not horizons or horizons[0] < 1 or horizons[-1] > 365:
        raise SystemExit("--horizons must be within 1..365")

    entries, prev = [], None
    for h in horizons:
        entry, prev = train_one_horizon(args, h, ts, log_dir, art_dir, prev)
        entries.append(entry)

    (art_dir / "registry.json").write_text(
        json.dumps({"trained_at": ts, "features": ALL_FEATURES, "models": entries}, indent=2, ensure_ascii=False),
        encoding="utf-8")
    logger.info("Saved %d model(s) + registry.json to %s", len(entries), art_dir)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
