import { useCallback, useEffect, useRef, useState } from 'react';
import type { FormEvent } from 'react';
import { Link, useParams, useSearchParams } from 'react-router-dom';
import { ArrowLeft, ArrowRight, BellPlus, ExternalLink, RefreshCw } from 'lucide-react';
import { ApiError, apiClient } from '../api/client';
import { FlightCalendar } from '../components/FlightCalendar';
import { PriceHistoryChart } from '../components/PriceHistoryChart';
import { ProbabilityBadge } from '../components/ProbabilityBadge';
import type { AvailableDate, TicketDetails } from '../types/api';
import {
  formatDate,
  formatDateTime,
  formatPrice,
  formatProbability,
  sanitizeExternalURL,
} from '../utils/format';
import {
  DEFAULT_HORIZON,
  HORIZON_OPTIONS,
  dateKey,
  daysUntil,
  effectiveHorizon,
  isHorizonOption,
} from '../utils/horizon';

const DATE_PARAM = /^\d{4}-\d{2}-\d{2}$/;

export function TicketDetailPage() {
  const { id } = useParams();
  const routeId = Number(id);
  const [searchParams, setSearchParams] = useSearchParams();

  const initialHorizon = Number(searchParams.get('horizon'));
  const initialDate = searchParams.get('date');

  const [details, setDetails] = useState<TicketDetails | null>(null);
  const [dates, setDates] = useState<AvailableDate[]>([]);
  const [selectedDate, setSelectedDate] = useState<string | null>(
    initialDate && DATE_PARAM.test(initialDate) ? initialDate : null,
  );
  const [horizonDays, setHorizonDays] = useState<number>(
    isHorizonOption(initialHorizon) ? initialHorizon : DEFAULT_HORIZON,
  );
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [savingAlert, setSavingAlert] = useState(false);
  const [minProbPct, setMinProbPct] = useState('70');
  const [targetPrice, setTargetPrice] = useState('');
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const requestId = useRef(0); // ignore responses of outdated selections

  const loadDetails = useCallback(async () => {
    if (!Number.isInteger(routeId) || routeId <= 0) {
      setError('Некорректный идентификатор маршрута');
      setLoading(false);
      return;
    }
    const current = ++requestId.current;
    setError('');
    try {
      const data = await apiClient.getTicketDetails(
        routeId,
        60,
        selectedDate ? horizonDays : undefined,
        selectedDate ?? undefined,
      );
      if (current === requestId.current) setDetails(data);
    } catch (err) {
      if (current === requestId.current) {
        setError(err instanceof ApiError ? err.message : 'Не удалось загрузить данные маршрута');
      }
    } finally {
      if (current === requestId.current) setLoading(false);
    }
  }, [routeId, selectedDate, horizonDays]);

  useEffect(() => {
    void loadDetails();
  }, [loadDetails]);

  useEffect(() => {
    if (!Number.isInteger(routeId) || routeId <= 0) return;
    apiClient
      .getAvailableDates(routeId)
      .then((res) => setDates(res.dates || []))
      .catch((err) => setError(err instanceof ApiError ? err.message : 'Не удалось загрузить доступные даты'));
  }, [routeId]);

  // keep the chosen flight shareable: /tickets/3?date=2027-01-15&horizon=30
  useEffect(() => {
    const next = new URLSearchParams();
    if (selectedDate) next.set('date', selectedDate);
    next.set('horizon', String(horizonDays));
    setSearchParams(next, { replace: true });
  }, [selectedDate, horizonDays, setSearchParams]);

  const handleSelectDate = (date: string) => {
    setNotice('');
    setSelectedDate(date);
  };

  const days = selectedDate ? daysUntil(selectedDate) : null;
  const effective = days !== null && days >= 1 ? effectiveHorizon(horizonDays, days) : null;

  const handleRefresh = async () => {
    if (!selectedDate) {
      setError('Сначала выберите дату вылета в календаре');
      return;
    }
    setRefreshing(true);
    setError('');
    setNotice('');
    try {
      const { prediction } = await apiClient.refreshPrediction(routeId, { departDate: selectedDate, horizonDays });
      setNotice(
        prediction.effective_horizon_days < prediction.horizon_days
          ? `Прогноз обновлён: окно сокращено до ${prediction.effective_horizon_days} дн. (вылет ${formatDate(selectedDate)})`
          : `Прогноз на ${prediction.horizon_days} дн. обновлён`,
      );
      await loadDetails();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'ML-сервис временно недоступен');
    } finally {
      setRefreshing(false);
    }
  };

  const handleCreateAlert = async (e: FormEvent) => {
    e.preventDefault();
    if (!selectedDate) return;
    const pct = Number(minProbPct);
    if (!Number.isFinite(pct) || pct < 0 || pct > 100) {
      setError('Порог вероятности должен быть от 0 до 100%');
      return;
    }
    let target: number | null = null;
    if (targetPrice.trim() !== '') {
      const num = Number(targetPrice);
      if (!Number.isFinite(num) || num <= 0) {
        setError('Целевая цена должна быть больше 0');
        return;
      }
      target = num;
    }
    setSavingAlert(true);
    setError('');
    setNotice('');
    try {
      await apiClient.upsertAlert(routeId, {
        depart_date: selectedDate,
        horizon_days: horizonDays,
        target_price: target,
        min_probability: pct / 100,
        is_enabled: true,
      });
      setNotice(`Алерт создан: рейс ${formatDate(selectedDate)}, горизонт ${horizonDays} дн.`);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Не удалось создать алерт');
    } finally {
      setSavingAlert(false);
    }
  };

  if (loading) {
    return <div className="center-state">Загрузка карточки маршрута...</div>;
  }

  if (!details) {
    return (
      <div>
        {error && <div className="alert-banner alert-error">{error}</div>}
        <Link to="/" className="btn btn-secondary">
          <ArrowLeft size={16} />
          <span>Назад к маршрутам</span>
        </Link>
      </div>
    );
  }

  const { route, latest_prediction, latest_prices, price_history, selected_flight } = details;
  const predictionOutdated =
    latest_prediction !== undefined && effective !== null && latest_prediction.effective_horizon_days !== effective;

  return (
    <div>
      <div style={{ marginBottom: '1rem' }}>
        <Link to="/" className="btn btn-secondary btn-sm">
          <ArrowLeft size={15} />
          <span>Все маршруты</span>
        </Link>
      </div>

      <div className="page-header">
        <div>
          <h1 className="page-title" style={{ display: 'flex', alignItems: 'center', gap: '0.6rem' }}>
            <span>{route.origin}</span>
            <ArrowRight size={22} color="#64748b" />
            <span>{route.destination}</span>
          </h1>
          <p className="page-subtitle">
            Маршрут #{route.route_id} · Добавлен {formatDateTime(route.added_at)}
          </p>
        </div>
      </div>

      {error && <div className="alert-banner alert-error">{error}</div>}
      {notice && <div className="alert-banner alert-success">{notice}</div>}

      <section className="card" style={{ marginBottom: '1.25rem' }}>
        <h2 style={{ margin: '0 0 0.85rem', fontSize: '1.05rem' }}>1. Дата вылета и период прогноза</h2>
        <div style={{ display: 'flex', gap: '2rem', flexWrap: 'wrap', alignItems: 'flex-start' }}>
          <FlightCalendar dates={dates} selected={selectedDate} onSelect={handleSelectDate} />

          <div style={{ flex: '1 1 260px' }}>
            <div className="muted" style={{ marginBottom: '0.25rem', fontWeight: 600 }}>
              Период прогноза
            </div>
            <div style={{ display: 'flex', gap: '0.35rem', flexWrap: 'wrap', marginBottom: '0.85rem' }}>
              {HORIZON_OPTIONS.map((days) => (
                <button
                  key={days}
                  type="button"
                  className={`btn btn-sm ${horizonDays === days ? 'btn-primary' : 'btn-secondary'}`}
                  aria-pressed={horizonDays === days}
                  onClick={() => setHorizonDays(days)}
                >
                  {days} дн.
                </button>
              ))}
            </div>

            {selectedDate && days !== null ? (
              <div style={{ marginBottom: '0.85rem' }}>
                <div>
                  <span className="muted">Вылет: </span>
                  <strong>{formatDate(selectedDate)}</strong>
                  <span className="muted"> · до вылета {days} дн.</span>
                </div>
                {effective !== null && effective < horizonDays ? (
                  <div className="alert-banner alert-info" style={{ marginTop: '0.6rem' }}>
                    Рейс вылетает через {days} дн., поэтому окно наблюдения сокращено с {horizonDays} до{' '}
                    {effective} дн.: падение цены после вылета не учитывается.
                  </div>
                ) : (
                  <div className="muted" style={{ marginTop: '0.4rem' }}>
                    Окно наблюдения: {horizonDays} дн. (до вылета достаточно времени)
                  </div>
                )}
              </div>
            ) : (
              <p className="muted" style={{ marginBottom: '0.85rem' }}>
                Выберите дату вылета в календаре — прогноз строится для конкретного рейса.
              </p>
            )}

            <button
              type="button"
              className="btn btn-primary"
              onClick={handleRefresh}
              disabled={refreshing || !selectedDate}
            >
              <RefreshCw size={16} />
              <span>{refreshing ? 'Обновление...' : `Прогноз на ${horizonDays} дн.`}</span>
            </button>
          </div>
        </div>
      </section>

      {selectedDate && (
        <section className="card" style={{ marginBottom: '1.25rem' }}>
          <h2 style={{ margin: '0 0 0.85rem', fontSize: '1.05rem' }}>2. Рейс и прогноз ML-модели</h2>

          {selected_flight ? (
            <div style={{ marginBottom: '0.85rem' }}>
              <div className="price-value">{formatPrice(selected_flight.price, selected_flight.currency)}</div>
              <div className="muted">
                Самый дешёвый вариант на {formatDate(selected_flight.depart_date)} ·{' '}
                {selected_flight.stops === 0 ? 'Прямой' : `Пересадок: ${selected_flight.stops}`}
                {selected_flight.airline ? ` · ${selected_flight.airline}` : ''}
              </div>
            </div>
          ) : (
            <div className="alert-banner alert-info">На эту дату нет актуальной цены — прогноз недоступен.</div>
          )}

          <div style={{ marginBottom: '0.85rem' }}>
            <ProbabilityBadge prediction={latest_prediction} />
          </div>
          {latest_prediction ? (
            <>
              <div className="form-row">
                <div>
                  <span className="muted">Вероятность падения: </span>
                  <strong>{formatProbability(latest_prediction.p_drop)}</strong>
                </div>
                <div>
                  <span className="muted">Запрошенный период: </span>
                  <strong>{latest_prediction.horizon_days} дн.</strong>
                </div>
                <div>
                  <span className="muted">Фактическое окно: </span>
                  <strong>{latest_prediction.effective_horizon_days} дн.</strong>
                </div>
                <div>
                  <span className="muted">Модель: </span>
                  <strong>{latest_prediction.model_name || `ID ${latest_prediction.model_id}`}</strong>
                </div>
                <div>
                  <span className="muted">Обновлено: </span>
                  <span>{formatDateTime(latest_prediction.predicted_at)}</span>
                </div>
              </div>
              {predictionOutdated && (
                <p className="muted" style={{ marginTop: '0.6rem' }}>
                  Прогноз рассчитан при окне {latest_prediction.effective_horizon_days} дн., сейчас окно —{' '}
                  {effective} дн. Нажмите «Прогноз на {horizonDays} дн.», чтобы пересчитать.
                </p>
              )}
            </>
          ) : (
            <p className="muted">
              Для рейса {formatDate(selectedDate)} и периода {horizonDays} дн. прогноз ещё не вычислен. Нажмите «Прогноз
              на {horizonDays} дн.».
            </p>
          )}

          {selected_flight && effective !== null && (
            <form
              className="form-row"
              onSubmit={handleCreateAlert}
              style={{ marginTop: '1.1rem', paddingTop: '1rem', borderTop: '1px solid var(--border)' }}
            >
              <div className="field">
                <label htmlFor="detail-alert-prob">Мин. вероятность падения (%)</label>
                <input
                  id="detail-alert-prob"
                  className="input"
                  type="number"
                  min="0"
                  max="100"
                  required
                  value={minProbPct}
                  onChange={(e) => setMinProbPct(e.target.value)}
                />
              </div>
              <div className="field">
                <label htmlFor="detail-alert-price">Целевая цена (опционально)</label>
                <input
                  id="detail-alert-price"
                  className="input"
                  type="number"
                  min="1"
                  step="1"
                  placeholder="Например, 7500"
                  value={targetPrice}
                  onChange={(e) => setTargetPrice(e.target.value)}
                />
              </div>
              <button type="submit" className="btn btn-secondary" disabled={savingAlert}>
                <BellPlus size={16} />
                <span>{savingAlert ? 'Сохранение...' : `Следить за рейсом (${horizonDays} дн.)`}</span>
              </button>
            </form>
          )}
        </section>
      )}

      <section className="card" style={{ marginBottom: '1.25rem' }}>
        <h2 style={{ margin: '0 0 0.85rem', fontSize: '1.05rem' }}>
          {selectedDate ? `Динамика цен на рейс ${formatDate(selectedDate)} (до 60 записей)` : 'Динамика цен (до 60 записей)'}
        </h2>
        <PriceHistoryChart snapshots={price_history} />
      </section>

      <section className="card">
        <h2 style={{ margin: '0 0 0.85rem', fontSize: '1.05rem' }}>Актуальные предложения по датам вылета</h2>
        {latest_prices.length === 0 ? (
          <p className="muted">Пока нет актуальных ценовых предложений от сборщика цен.</p>
        ) : (
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>Дата вылета</th>
                  <th>Пересадки</th>
                  <th>Цена</th>
                  <th>Авиакомпания</th>
                  <th>Наблюдение</th>
                  <th>Действия</th>
                </tr>
              </thead>
              <tbody>
                {latest_prices.map((lp) => {
                  const safeUrl = sanitizeExternalURL(lp.link);
                  const key = dateKey(lp.depart_date);
                  const selectable = daysUntil(key) >= 1;
                  return (
                    <tr key={`${lp.depart_date}-${lp.stops}`}>
                      <td>{formatDate(lp.depart_date)}</td>
                      <td>{lp.stops === 0 ? 'Прямой' : lp.stops}</td>
                      <td><strong>{formatPrice(lp.price, lp.currency)}</strong></td>
                      <td>{lp.airline || '—'}</td>
                      <td>{formatDate(lp.observed_date)}</td>
                      <td style={{ display: 'flex', gap: '0.35rem', flexWrap: 'wrap' }}>
                        {selectable && (
                          <button
                            type="button"
                            className="btn btn-secondary btn-sm"
                            aria-pressed={selectedDate === key}
                            onClick={() => handleSelectDate(key)}
                          >
                            Выбрать дату
                          </button>
                        )}
                        {safeUrl && (
                          <a href={safeUrl} target="_blank" rel="noopener noreferrer" className="btn btn-secondary btn-sm">
                            <ExternalLink size={13} />
                            <span>Открыть</span>
                          </a>
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </div>
  );
}
