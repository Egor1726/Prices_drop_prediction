import { TrendingDown, Minus } from 'lucide-react';
import type { Prediction } from '../types/api';
import { formatProbability } from '../utils/format';

export function ProbabilityBadge({ prediction }: { prediction?: Prediction }) {
  if (!prediction) {
    return <span className="badge badge-muted">Прогноз ещё не получен</span>;
  }

  const pct = formatProbability(prediction.p_drop);
  if (prediction.drop_predicted) {
    return (
      <span className="badge badge-emerald">
        <TrendingDown size={14} />
        <span>Падение: {pct} (за {prediction.horizon_days} дн.)</span>
      </span>
    );
  }

  return (
    <span className="badge badge-amber">
      <Minus size={14} />
      <span>Стабильно: {pct} (за {prediction.horizon_days} дн.)</span>
    </span>
  );
}
