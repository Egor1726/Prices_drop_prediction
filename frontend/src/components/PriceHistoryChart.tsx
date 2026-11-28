import type { PriceSnapshot } from '../types/api';
import { formatDate, formatPrice } from '../utils/format';

interface PriceHistoryChartProps {
  snapshots: PriceSnapshot[];
}

export function PriceHistoryChart({ snapshots }: PriceHistoryChartProps) {
  if (snapshots.length === 0) {
    return (
      <div className="center-state">
        История цен пока пуста. Снимки появятся после работы скрапера или добавления вручную.
      </div>
    );
  }

  const ordered = [...snapshots].reverse();
  const prices = ordered.map((s) => s.price);
  const minPrice = Math.min(...prices);
  const maxPrice = Math.max(...prices);
  const currency = ordered[0]?.currency || 'RUB';

  const width = 640;
  const height = 220;
  const padX = 24;
  const padY = 20;
  const plotW = width - padX * 2;
  const plotH = height - padY * 2;
  const spread = maxPrice - minPrice || 1;

  const points = ordered.map((item, idx) => {
    const x = ordered.length === 1 ? padX + plotW / 2 : padX + (idx / (ordered.length - 1)) * plotW;
    const y = padY + plotH - ((item.price - minPrice) / spread) * plotH;
    return { x, y, item };
  });

  const linePath = points.map((p, idx) => `${idx === 0 ? 'M' : 'L'} ${p.x.toFixed(1)} ${p.y.toFixed(1)}`).join(' ');
  const areaPath = `${linePath} L ${points[points.length - 1].x.toFixed(1)} ${(padY + plotH).toFixed(1)} L ${points[0].x.toFixed(1)} ${(padY + plotH).toFixed(1)} Z`;

  return (
    <div>
      <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: '0.5rem' }}>
        <span className="muted">Минимум: {formatPrice(minPrice, currency)}</span>
        <span className="muted">Максимум: {formatPrice(maxPrice, currency)}</span>
      </div>
      <svg
        viewBox={`0 0 ${width} ${height}`}
        style={{ width: '100%', height: 'auto', display: 'block', overflow: 'visible' }}
        role="img"
        aria-label="График истории цен"
      >
        <defs>
          <linearGradient id="priceAreaGrad" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor="#2563eb" stopOpacity="0.25" />
            <stop offset="100%" stopColor="#2563eb" stopOpacity="0.02" />
          </linearGradient>
        </defs>
        <line x1={padX} y1={padY + plotH} x2={padX + plotW} y2={padY + plotH} stroke="#e2e8f0" strokeWidth="1" />
        <path d={areaPath} fill="url(#priceAreaGrad)" />
        <path d={linePath} fill="none" stroke="#2563eb" strokeWidth="2.5" strokeLinejoin="round" strokeLinecap="round" />
        {points.map((p, idx) => (
          <circle key={`${p.item.observed_date}-${idx}`} cx={p.x} cy={p.y} r="4" fill="#2563eb" stroke="#ffffff" strokeWidth="1.5">
            <title>
              {formatDate(p.item.observed_date)}: {formatPrice(p.item.price, p.item.currency)}
            </title>
          </circle>
        ))}
      </svg>
    </div>
  );
}
