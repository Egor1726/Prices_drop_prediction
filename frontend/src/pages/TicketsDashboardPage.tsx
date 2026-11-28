import { useCallback, useEffect, useState } from 'react';
import type { FormEvent } from 'react';
import { Link } from 'react-router-dom';
import { ArrowRight, BellPlus, Plus, RefreshCw, Trash2 } from 'lucide-react';
import { ApiError, apiClient } from '../api/client';
import { ProbabilityBadge } from '../components/ProbabilityBadge';
import type { Airport, TicketOverview } from '../types/api';
import { formatDate, formatPrice } from '../utils/format';

export function TicketsDashboardPage() {
  const [tickets, setTickets] = useState<TicketOverview[]>([]);
  const [airports, setAirports] = useState<Airport[]>([]);
  const [maxFlights, setMaxFlights] = useState(5);
  const [origin, setOrigin] = useState('SVO');
  const [destination, setDestination] = useState('LED');
  const [horizonDays, setHorizonDays] = useState(60);
  const [loading, setLoading] = useState(true);
  const [busyId, setBusyId] = useState<number | null>(null);
  const [creating, setCreating] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');

  const loadData = useCallback(async () => {
    setError('');
    try {
      const [ticketsRes, airportsRes] = await Promise.all([
        apiClient.listTickets(),
        apiClient.listAirports(),
      ]);
      setTickets(ticketsRes.tickets || []);
      setMaxFlights(ticketsRes.max_analyzed_flights || 5);
      const list = airportsRes.airports || [];
      setAirports(list);
      if (list.length >= 2) {
        setOrigin((prev) => (list.some((a) => a.iata_code === prev) ? prev : list[0].iata_code));
        setDestination((prev) => (list.some((a) => a.iata_code === prev) ? prev : list[1].iata_code));
      }
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Ошибка загрузки маршрутов');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadData();
  }, [loadData]);

  const limitReached = tickets.length >= maxFlights;

  const handleCreateRoute = async (e: FormEvent) => {
    e.preventDefault();
    setError('');
    setNotice('');
    if (origin === destination) {
      setError('Аэропорт вылета и прилёта не могут совпадать');
      return;
    }
    setCreating(true);
    try {
      await apiClient.createRoute(origin, destination);
      setNotice(`Маршрут ${origin} → ${destination} добавлен в анализ`);
      await loadData();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Не удалось добавить маршрут');
    } finally {
      setCreating(false);
    }
  };

  const handleRefreshPrediction = async (routeId: number) => {
    setBusyId(routeId);
    setError('');
    setNotice('');
    try {
      await apiClient.refreshPrediction(routeId, horizonDays);
      setNotice(`Прогноз ML на ${horizonDays} дн. успешно обновлён`);
      await loadData();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Сервис ML временно недоступен');
    } finally {
      setBusyId(null);
    }
  };

  const handleQuickAlert = async (routeId: number) => {
    setBusyId(routeId);
    setError('');
    setNotice('');
    try {
      await apiClient.upsertAlert(routeId, { min_probability: 0.7, is_enabled: true });
      setNotice('Алерт создан (порог вероятности 70%)');
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Не удалось создать алерт');
    } finally {
      setBusyId(null);
    }
  };

  const handleDeleteRoute = async (routeId: number) => {
    setBusyId(routeId);
    setError('');
    setNotice('');
    try {
      await apiClient.deleteRoute(routeId);
      setNotice('Маршрут удалён из активного анализа');
      await loadData();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Не удалось удалить маршрут');
    } finally {
      setBusyId(null);
    }
  };

  return (
    <div>
      <div className="page-header">
        <div>
          <h1 className="page-title">Анализ цен на авиабилеты</h1>
          <p className="page-subtitle">
            Вероятность снижения цены на выбранном горизонте (1–365 дней) по данным скрапера и ML-модели
          </p>
        </div>

        <div style={{ display: 'flex', alignItems: 'center', gap: '0.75rem', flexWrap: 'wrap' }}>
          <div className="field" style={{ minWidth: '175px' }}>
            <label htmlFor="dashboard-horizon">Горизонт прогноза</label>
            <select
              id="dashboard-horizon"
              className="select"
              value={horizonDays}
              onChange={(e) => setHorizonDays(Number(e.target.value))}
            >
              <option value={7}>7 дней (неделя)</option>
              <option value={14}>14 дней (2 недели)</option>
              <option value={30}>30 дней (месяц)</option>
              <option value={60}>60 дней (2 месяца)</option>
              <option value={90}>90 дней (3 месяца)</option>
            </select>
          </div>

          <div className="mvp-meter" aria-label="Лимит MVP маршрутов">
          <div>
            <div style={{ fontWeight: 700, fontSize: '0.92rem' }}>
              {tickets.length} / {maxFlights} маршрутов в анализе
            </div>
            <div className="muted">Ограничение MVP</div>
          </div>
            <div className="meter-bar">
              <div
                className="meter-fill"
                style={{ width: `${Math.min(100, (tickets.length / maxFlights) * 100)}%` }}
              />
            </div>
          </div>
        </div>
      </div>

      {error && <div className="alert-banner alert-error">{error}</div>}
      {notice && <div className="alert-banner alert-success">{notice}</div>}

      <section className="card" style={{ marginBottom: '1.5rem' }}>
        <h2 style={{ margin: '0 0 0.85rem', fontSize: '1.05rem' }}>Добавить направление в анализ</h2>
        {limitReached && (
          <div className="alert-banner alert-info">
            Достигнут лимит MVP ({maxFlights} активных маршрутов). Деактивируйте один из текущих, чтобы добавить новый.
          </div>
        )}
        <form className="form-row" onSubmit={handleCreateRoute}>
          <div className="field">
            <label htmlFor="route-origin">Откуда</label>
            <select
              id="route-origin"
              className="select"
              value={origin}
              onChange={(e) => setOrigin(e.target.value)}
              disabled={limitReached || airports.length === 0}
            >
              {airports.map((a) => (
                <option key={a.iata_code} value={a.iata_code}>
                  {a.iata_code} — {a.name}
                </option>
              ))}
            </select>
          </div>

          <div className="field">
            <label htmlFor="route-destination">Куда</label>
            <select
              id="route-destination"
              className="select"
              value={destination}
              onChange={(e) => setDestination(e.target.value)}
              disabled={limitReached || airports.length === 0}
            >
              {airports.map((a) => (
                <option key={a.iata_code} value={a.iata_code}>
                  {a.iata_code} — {a.name}
                </option>
              ))}
            </select>
          </div>

          <button type="submit" className="btn btn-primary" disabled={limitReached || creating || airports.length === 0}>
            <Plus size={16} />
            <span>{creating ? 'Добавление...' : 'Добавить маршрут'}</span>
          </button>
        </form>
      </section>

      {loading ? (
        <div className="center-state">Загрузка маршрутов...</div>
      ) : tickets.length === 0 ? (
        <div className="card center-state">
          Пока нет активных направлений. Добавьте первый маршрут выше, чтобы начать отслеживание.
        </div>
      ) : (
        <div className="grid-cards">
          {tickets.map(({ route, latest_price, latest_prediction }) => (
            <article key={route.route_id} className="card">
              <div className="route-header">
                <div className="route-codes">
                  <span>{route.origin}</span>
                  <ArrowRight size={18} color="#64748b" />
                  <span>{route.destination}</span>
                </div>
                <span className="badge badge-blue">#{route.route_id}</span>
              </div>

              <div style={{ marginBottom: '0.8rem' }}>
                {latest_price ? (
                  <>
                    <div className="price-value">{formatPrice(latest_price.price, latest_price.currency)}</div>
                    <div className="muted">
                      Вылет {formatDate(latest_price.depart_date)} ·{' '}
                      {latest_price.stops === 0 ? 'Прямой' : `Пересадок: ${latest_price.stops}`}
                      {latest_price.airline ? ` · ${latest_price.airline}` : ''}
                    </div>
                  </>
                ) : (
                  <div className="muted">Цены ещё собираются скрапером</div>
                )}
              </div>

              <div>
                <ProbabilityBadge prediction={latest_prediction} />
              </div>

              <div className="card-actions">
                <Link to={`/tickets/${route.route_id}`} className="btn btn-secondary btn-sm">
                  Подробнее
                </Link>
                <button
                  type="button"
                  className="btn btn-secondary btn-sm"
                  disabled={busyId === route.route_id}
                  onClick={() => handleRefreshPrediction(route.route_id)}
                >
                  <RefreshCw size={14} />
                  <span>Прогноз ML</span>
                </button>
                <button
                  type="button"
                  className="btn btn-secondary btn-sm"
                  disabled={busyId === route.route_id}
                  onClick={() => handleQuickAlert(route.route_id)}
                  title="Отслеживать снижение цены"
                >
                  <BellPlus size={14} />
                  <span>Алерт</span>
                </button>
                <button
                  type="button"
                  className="btn btn-danger btn-sm"
                  disabled={busyId === route.route_id}
                  onClick={() => handleDeleteRoute(route.route_id)}
                  aria-label={`Удалить маршрут ${route.origin}-${route.destination}`}
                >
                  <Trash2 size={14} />
                </button>
              </div>
            </article>
          ))}
        </div>
      )}
    </div>
  );
}
