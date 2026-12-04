import { TrendingDown, Minus } from 'lucide-react';
import type { Prediction } from '../types/api';
import { formatProbability } from '../utils/format';

export function ProbabilityBadge({ prediction }: { prediction?: Prediction }) {
  if (!prediction) {
    return <span className="badge badge-muted">Прогноз ещё не получен</span>;
  }

  const pct = formatProbability(prediction.p_drop);
  // the window never reaches past the departure date: show the real one when it was shortened
  const window = prediction.effective_horizon_days ?? prediction.horizon_days;
  const windowLabel =
    window < prediction.horizon_days ? `за ${window} дн. из ${prediction.horizon_days}` : `за ${window} дн.`;
  if (prediction.drop_predicted) {
    return (
      <span className="badge badge-emerald">
        <TrendingDown size={14} />
        <span>Падение: {pct} ({windowLabel})</span>
      </span>
    );
  }

  return (
    <span className="badge badge-amber">
      <Minus size={14} />
      <span>Стабильно: {pct} ({windowLabel})</span>
    </span>
  );
}
