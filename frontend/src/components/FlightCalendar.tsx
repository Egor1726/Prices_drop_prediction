import { useMemo, useState } from 'react';
import { ChevronLeft, ChevronRight } from 'lucide-react';
import type { AvailableDate } from '../types/api';
import { dateKey } from '../utils/horizon';
import { formatPrice } from '../utils/format';

const WEEKDAYS = ['Пн', 'Вт', 'Ср', 'Чт', 'Пт', 'Сб', 'Вс'];

interface Props {
  /** Dates that have a current offer; every other day is disabled. */
  dates: AvailableDate[];
  /** Selected departure date, YYYY-MM-DD. */
  selected: string | null;
  onSelect: (date: string) => void;
}

function pad(n: number): string {
  return String(n).padStart(2, '0');
}

export function FlightCalendar({ dates, selected, onSelect }: Props) {
  const byDate = useMemo(() => {
    const map = new Map<string, AvailableDate>();
    dates.forEach((d) => map.set(dateKey(d.depart_date), d));
    return map;
  }, [dates]);

  const keys = useMemo(() => [...byDate.keys()].sort(), [byDate]);
  const firstMonth = keys.length > 0 ? keys[0].slice(0, 7) : null;
  const lastMonth = keys.length > 0 ? keys[keys.length - 1].slice(0, 7) : null;

  const [month, setMonth] = useState<string | null>(null); // YYYY-MM the user navigated to
  const visibleMonth = month ?? (selected ? selected.slice(0, 7) : firstMonth);

  if (!visibleMonth) {
    return <p className="muted">Пока нет дат с актуальными ценами от сборщика.</p>;
  }

  const [year, monthIndex] = visibleMonth.split('-').map(Number).map((n, i) => (i === 1 ? n - 1 : n));
  const first = new Date(Date.UTC(year, monthIndex, 1));
  const offset = (first.getUTCDay() + 6) % 7; // Monday first
  const daysInMonth = new Date(Date.UTC(year, monthIndex + 1, 0)).getUTCDate();
  const title = first.toLocaleDateString('ru-RU', { month: 'long', year: 'numeric', timeZone: 'UTC' });

  const shift = (delta: number) => {
    const next = new Date(Date.UTC(year, monthIndex + delta, 1));
    setMonth(`${next.getUTCFullYear()}-${pad(next.getUTCMonth() + 1)}`);
  };

  const cells: (number | null)[] = [
    ...Array<null>(offset).fill(null),
    ...Array.from({ length: daysInMonth }, (_, i) => i + 1),
  ];

  return (
    <div className="calendar">
      <div className="calendar-head">
        <button
          type="button"
          className="btn btn-secondary btn-sm"
          onClick={() => shift(-1)}
          disabled={visibleMonth <= (firstMonth ?? visibleMonth)}
          aria-label="Предыдущий месяц"
        >
          <ChevronLeft size={15} />
        </button>
        <strong className="calendar-title">{title}</strong>
        <button
          type="button"
          className="btn btn-secondary btn-sm"
          onClick={() => shift(1)}
          disabled={visibleMonth >= (lastMonth ?? visibleMonth)}
          aria-label="Следующий месяц"
        >
          <ChevronRight size={15} />
        </button>
      </div>

      <div className="calendar-grid" role="grid" aria-label={`Даты вылета, ${title}`}>
        {WEEKDAYS.map((w) => (
          <div key={w} className="calendar-weekday">{w}</div>
        ))}
        {cells.map((day, i) => {
          if (day === null) return <div key={`empty-${i}`} />;
          const key = `${visibleMonth}-${pad(day)}`;
          const offer = byDate.get(key);
          const isSelected = key === selected;
          return (
            <button
              key={key}
              type="button"
              className={`calendar-day${offer ? ' has-offer' : ''}${isSelected ? ' selected' : ''}`}
              disabled={!offer}
              aria-pressed={isSelected}
              aria-label={offer ? `${key}, от ${formatPrice(offer.min_price, offer.currency)}` : `${key}, нет цен`}
              onClick={() => onSelect(key)}
            >
              <span className="calendar-day-num">{day}</span>
              {offer && <span className="calendar-day-price">{Math.round(offer.min_price).toLocaleString('ru-RU')}</span>}
            </button>
          );
        })}
      </div>
      <p className="muted calendar-hint">Доступны только даты с актуальной ценой. Под числом — минимальная цена.</p>
    </div>
  );
}
