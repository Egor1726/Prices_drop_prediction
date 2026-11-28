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

export function TicketDetailPage() {
  const { id } = useParams();
  const routeId = Number(id);

  const [details, setDetails] = useState<TicketDetails | null>(null);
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
      const data = await apiClient.getTicketDetails(routeId, 60);
      setDetails(data);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Не удалось загрузить данные маршрута');
    } finally {
      setLoading(false);
    }
  }, [routeId]);

  useEffect(() => {
    void loadDetails();
  }, [loadDetails]);

  const handleRefresh = async () => {
    setRefreshing(true);
    setError('');
    setNotice('');
    try {
      await apiClient.refreshPrediction(routeId);
      setNotice('Прогноз ML обновлён');
      await loadDetails();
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

        <button type="button" className="btn btn-primary" onClick={handleRefresh} disabled={refreshing}>
          <RefreshCw size={16} />
          <span>{refreshing ? 'Обновление...' : 'Запросить прогноз ML'}</span>
        </button>
      </div>

      {error && <div className="alert-banner alert-error">{error}</div>}
      {notice && <div className="alert-banner alert-success">{notice}</div>}

      <section className="card" style={{ marginBottom: '1.25rem' }}>
        <h2 style={{ margin: '0 0 0.85rem', fontSize: '1.05rem' }}>Прогноз ML-модели</h2>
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
          <p className="muted">Прогноз ещё не вычислен. Нажмите «Запросить прогноз ML».</p>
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
