import { useCallback, useEffect, useState } from 'react';
import { Link, useParams } from 'react-router-dom';
import { ArrowLeft, ArrowRight, ExternalLink, RefreshCw } from 'lucide-react';
import { ApiError, apiClient } from '../api/client';
import { PriceHistoryChart } from '../components/PriceHistoryChart';
import { ProbabilityBadge } from '../components/ProbabilityBadge';
import type { TicketDetails } from '../types/api';
import {
  formatDate,
  formatDateTime,
  formatPrice,
  formatProbability,
  sanitizeExternalURL,
} from '../utils/format';

const HORIZON_PRESETS = [
  { days: 7, label: '7 дн.' },
  { days: 14, label: '14 дн.' },
  { days: 30, label: '30 дн.' },
  { days: 60, label: '60 дн.' },
];

export function TicketDetailPage() {
  const { id } = useParams();
  const routeId = Number(id);

  const [details, setDetails] = useState<TicketDetails | null>(null);
  const [horizonDays, setHorizonDays] = useState<number>(60);
  const [filterByHorizon, setFilterByHorizon] = useState<boolean>(false);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');

  const loadDetails = useCallback(async () => {
    if (!Number.isInteger(routeId) || routeId <= 0) {
      setError('Некорректный идентификатор маршрута');
      setLoading(false);
      return;
    }
    setError('');
    try {
      const data = await apiClient.getTicketDetails(
        routeId,
        60,
        filterByHorizon ? horizonDays : undefined,
      );
      setDetails(data);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Не удалось загрузить данные маршрута');
    } finally {
      setLoading(false);
    }
  }, [routeId, filterByHorizon, horizonDays]);

  useEffect(() => {
    void loadDetails();
  }, [loadDetails]);

  const handleSelectHorizon = (days: number) => {
    if (!Number.isFinite(days)) return;
    const clamped = Math.max(1, Math.min(365, Math.round(days)));
    setHorizonDays(clamped);
  };

  const handleRefresh = async () => {
    if (!Number.isInteger(horizonDays) || horizonDays < 1 || horizonDays > 365) {
      setError('Период прогноза должен быть от 1 до 365 дней');
      return;
    }
    setRefreshing(true);
    setError('');
    setNotice('');
    try {
      await apiClient.refreshPrediction(routeId, horizonDays);
      setFilterByHorizon(true);
      setNotice(`Прогноз ML на ${horizonDays} дн. обновлён`);
      const data = await apiClient.getTicketDetails(routeId, 60, horizonDays);
      setDetails(data);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'ML-сервис временно недоступен');
    } finally {
      setRefreshing(false);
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

  const { route, latest_prediction, latest_prices, price_history } = details;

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

        <div style={{ display: 'flex', alignItems: 'flex-end', gap: '0.6rem', flexWrap: 'wrap' }}>
          <div>
            <div className="muted" style={{ marginBottom: '0.25rem', fontWeight: 600 }}>
              Период прогноза
            </div>
            <div style={{ display: 'flex', alignItems: 'center', gap: '0.35rem', flexWrap: 'wrap' }}>
              {HORIZON_PRESETS.map((preset) => (
                <button
                  key={preset.days}
                  type="button"
                  className={`btn btn-sm ${horizonDays === preset.days ? 'btn-primary' : 'btn-secondary'}`}
                  onClick={() => handleSelectHorizon(preset.days)}
                >
                  {preset.label}
                </button>
              ))}
              <input
                aria-label="Свой период прогноза в днях"
                className="input"
                type="number"
                min={1}
                max={365}
                value={horizonDays}
                onChange={(e) => handleSelectHorizon(Number(e.target.value))}
                style={{ width: '82px', padding: '0.35rem 0.55rem' }}
              />
            </div>
          </div>

          <button type="button" className="btn btn-primary" onClick={handleRefresh} disabled={refreshing}>
            <RefreshCw size={16} />
            <span>{refreshing ? 'Обновление...' : `Прогноз на ${horizonDays} дн.`}</span>
          </button>
        </div>
      </div>

      {error && <div className="alert-banner alert-error">{error}</div>}
      {notice && <div className="alert-banner alert-success">{notice}</div>}

      <section className="card" style={{ marginBottom: '1.25rem' }}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '0.75rem', flexWrap: 'wrap', marginBottom: '0.85rem' }}>
          <h2 style={{ margin: 0, fontSize: '1.05rem' }}>Прогноз ML-модели</h2>
          <label style={{ display: 'inline-flex', alignItems: 'center', gap: '0.4rem', fontSize: '0.85rem', color: 'var(--text-muted)', cursor: 'pointer' }}>
            <input
              type="checkbox"
              checked={filterByHorizon}
              onChange={(e) => setFilterByHorizon(e.target.checked)}
            />
            <span>Показать прогноз только для {horizonDays} дн.</span>
          </label>
        </div>
        <div style={{ marginBottom: '0.85rem' }}>
          <ProbabilityBadge prediction={latest_prediction} />
        </div>
        {latest_prediction ? (
          <div className="form-row">
            <div>
              <span className="muted">Вероятность падения: </span>
              <strong>{formatProbability(latest_prediction.p_drop)}</strong>
            </div>
            <div>
              <span className="muted">Горизонт анализа: </span>
              <strong>{latest_prediction.horizon_days} дней</strong>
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
        ) : (
          <p className="muted">
            {filterByHorizon
              ? `Прогноз для горизонта ${horizonDays} дн. ещё не сохранён. Нажмите «Прогноз на ${horizonDays} дн.».`
              : 'Прогноз ещё не вычислен. Выберите период и нажмите «Прогноз».'}
          </p>
        )}
      </section>

      <section className="card" style={{ marginBottom: '1.25rem' }}>
        <h2 style={{ margin: '0 0 0.85rem', fontSize: '1.05rem' }}>Динамика цен (до 60 записей)</h2>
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
                  <th>Ссылка</th>
                </tr>
              </thead>
              <tbody>
                {latest_prices.map((lp) => {
                  const safeUrl = sanitizeExternalURL(lp.link);
                  return (
                    <tr key={`${lp.depart_date}-${lp.stops}`}>
                      <td>{formatDate(lp.depart_date)}</td>
                      <td>{lp.stops === 0 ? 'Прямой' : lp.stops}</td>
                      <td><strong>{formatPrice(lp.price, lp.currency)}</strong></td>
                      <td>{lp.airline || '—'}</td>
                      <td>{formatDate(lp.observed_date)}</td>
                      <td>
                        {safeUrl ? (
                          <a
                            href={safeUrl}
                            target="_blank"
                            rel="noopener noreferrer"
                            className="btn btn-secondary btn-sm"
                          >
                            <ExternalLink size={13} />
                            <span>Открыть</span>
                          </a>
                        ) : (
                          '—'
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
