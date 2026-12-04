import { useCallback, useEffect, useState } from 'react';
import type { FormEvent } from 'react';
import { Link } from 'react-router-dom';
import { ArrowRight, BellRing, Plus, Trash2 } from 'lucide-react';
import { ApiError, apiClient } from '../api/client';
import { ProbabilityBadge } from '../components/ProbabilityBadge';
import type { AlertStatus, AvailableDate, TicketOverview } from '../types/api';
import { formatDate, formatPrice, formatProbability, translateTriggerReason } from '../utils/format';
import { DEFAULT_HORIZON, HORIZON_OPTIONS, dateKey, describeWindow } from '../utils/horizon';

export function AlertsPage() {
  const [alerts, setAlerts] = useState<AlertStatus[]>([]);
  const [tickets, setTickets] = useState<TicketOverview[]>([]);
  const [selectedRouteId, setSelectedRouteId] = useState<string>('');
  const [routeDates, setRouteDates] = useState<AvailableDate[]>([]);
  const [departDate, setDepartDate] = useState<string>('');
  const [horizonDays, setHorizonDays] = useState<number>(DEFAULT_HORIZON);
  const [targetPrice, setTargetPrice] = useState('');
  const [minProbPct, setMinProbPct] = useState('70');
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');

  const loadAll = useCallback(async () => {
    setError('');
    try {
      const [alertsRes, ticketsRes] = await Promise.all([
        apiClient.listAlerts(),
        apiClient.listTickets(),
      ]);
      setAlerts(alertsRes.alerts || []);
      const routeList = ticketsRes.tickets || [];
      setTickets(routeList);
      if (routeList.length > 0) {
        setSelectedRouteId((prev) =>
          routeList.some((t) => String(t.route.route_id) === prev)
            ? prev
            : String(routeList[0].route.route_id),
        );
      }
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Не удалось загрузить алерты');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  // the flight date is picked among the dates that currently have a price
  useEffect(() => {
    const routeId = Number(selectedRouteId);
    if (!Number.isInteger(routeId) || routeId <= 0) return;
    let cancelled = false;
    apiClient
      .getAvailableDates(routeId)
      .then((res) => {
        if (cancelled) return;
        const list = res.dates || [];
        setRouteDates(list);
        setDepartDate((prev) =>
          list.some((d) => dateKey(d.depart_date) === prev) ? prev : list.length > 0 ? dateKey(list[0].depart_date) : '',
        );
      })
      .catch((err) => {
        if (!cancelled) setError(err instanceof ApiError ? err.message : 'Не удалось загрузить доступные даты');
      });
    return () => {
      cancelled = true;
    };
  }, [selectedRouteId]);

  const handleSaveAlert = async (e: FormEvent) => {
    e.preventDefault();
    const routeId = Number(selectedRouteId);
    const pct = Number(minProbPct);
    if (!Number.isInteger(routeId) || routeId <= 0) {
      setError('Выберите маршрут для отслеживания');
      return;
    }
    if (!departDate) {
      setError('Выберите дату вылета: алерт привязан к конкретному рейсу');
      return;
    }
    if (!Number.isFinite(pct) || pct < 0 || pct > 100) {
      setError('Порог вероятности должен быть от 0 до 100%');
      return;
    }
    let parsedTarget: number | null = null;
    if (targetPrice.trim() !== '') {
      const num = Number(targetPrice);
      if (!Number.isFinite(num) || num <= 0) {
        setError('Целевая цена должна быть больше 0');
        return;
      }
      parsedTarget = num;
    }

    setSaving(true);
    setError('');
    setNotice('');
    try {
      await apiClient.upsertAlert(routeId, {
        depart_date: departDate,
        horizon_days: horizonDays,
        target_price: parsedTarget,
        min_probability: pct / 100,
        is_enabled: true,
      });
      setNotice('Подписка на уведомление сохранена');
      await loadAll();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Не удалось сохранить алерт');
    } finally {
      setSaving(false);
    }
  };

  const handleToggle = async (item: AlertStatus) => {
    setError('');
    try {
      await apiClient.upsertAlert(item.alert.route_id, {
        depart_date: dateKey(item.alert.depart_date),
        horizon_days: item.alert.horizon_days,
        target_price: item.alert.target_price ?? null,
        min_probability: item.alert.min_probability,
        is_enabled: !item.alert.is_enabled,
      });
      await loadAll();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Не удалось обновить статус алерта');
    }
  };

  const handleDelete = async (item: AlertStatus) => {
    setError('');
    try {
      await apiClient.deleteAlert(item.alert.route_id, dateKey(item.alert.depart_date), item.alert.horizon_days);
      setNotice('Подписка удалена');
      await loadAll();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Не удалось удалить подписку');
    }
  };

  return (
    <div>
      <div className="page-header">
        <div>
          <h1 className="page-title">Подписки и алерты снижения цен</h1>
          <p className="page-subtitle">
            Алерт привязан к рейсу (маршрут + дата вылета) и периоду прогноза. По мере приближения вылета окно сокращается, и прогноз пересчитывается моделью ближайшего горизонта
          </p>
        </div>
      </div>

      {error && <div className="alert-banner alert-error">{error}</div>}
      {notice && <div className="alert-banner alert-success">{notice}</div>}

      <section className="card" style={{ marginBottom: '1.5rem' }}>
        <h2 style={{ margin: '0 0 0.85rem', fontSize: '1.05rem' }}>Настроить подписку</h2>
        <form className="form-row" onSubmit={handleSaveAlert}>
          <div className="field">
            <label htmlFor="alert-route">Маршрут</label>
            <select
              id="alert-route"
              className="select"
              value={selectedRouteId}
              onChange={(e) => setSelectedRouteId(e.target.value)}
              disabled={tickets.length === 0}
            >
              {tickets.map((t) => (
                <option key={t.route.route_id} value={t.route.route_id}>
                  {t.route.origin} → {t.route.destination} (#{t.route.route_id})
                </option>
              ))}
            </select>
          </div>

          <div className="field">
            <label htmlFor="alert-date">Дата вылета</label>
            <select
              id="alert-date"
              className="select"
              value={departDate}
              onChange={(e) => setDepartDate(e.target.value)}
              disabled={routeDates.length === 0}
            >
              {routeDates.length === 0 && <option value="">Нет дат с ценами</option>}
              {routeDates.map((d) => (
                <option key={d.depart_date} value={dateKey(d.depart_date)}>
                  {formatDate(d.depart_date)} — от {formatPrice(d.min_price, d.currency)}
                </option>
              ))}
            </select>
          </div>

          <div className="field">
            <label htmlFor="alert-horizon">Период прогноза</label>
            <select
              id="alert-horizon"
              className="select"
              value={horizonDays}
              onChange={(e) => setHorizonDays(Number(e.target.value))}
            >
              {HORIZON_OPTIONS.map((days) => (
                <option key={days} value={days}>
                  {days} дн.
                </option>
              ))}
            </select>
          </div>

          <div className="field">
            <label htmlFor="alert-price">Целевая цена (опционально)</label>
            <input
              id="alert-price"
              className="input"
              type="number"
              min="1"
              step="1"
              placeholder="Например, 7500"
              value={targetPrice}
              onChange={(e) => setTargetPrice(e.target.value)}
            />
          </div>

          <div className="field">
            <label htmlFor="alert-prob">Мин. вероятность падения (%)</label>
            <input
              id="alert-prob"
              className="input"
              type="number"
              min="0"
              max="100"
              required
              value={minProbPct}
              onChange={(e) => setMinProbPct(e.target.value)}
            />
          </div>

          <button type="submit" className="btn btn-primary" disabled={saving || tickets.length === 0 || !departDate}>
            <Plus size={16} />
            <span>{saving ? 'Сохранение...' : 'Сохранить алерт'}</span>
          </button>
        </form>
      </section>

      {loading ? (
        <div className="center-state">Загрузка подписок...</div>
      ) : alerts.length === 0 ? (
        <div className="card center-state">
          У вас пока нет активных алертов. Выберите рейс (дату вылета) и период прогноза выше или на странице маршрута.
        </div>
      ) : (
        <div className="grid-cards">
          {alerts.map((item) => (
            <article key={item.alert.id} className="card">
              <div className="route-header">
                <div className="route-codes">
                  <span>{item.route.origin}</span>
                  <ArrowRight size={18} color="#64748b" />
                  <span>{item.route.destination}</span>
                </div>
                {item.expired ? (
                  <span className="badge badge-muted">Рейс вылетел</span>
                ) : item.triggered ? (
                  <span className="badge badge-emerald">
                    <BellRing size={13} />
                    <span>Сработал</span>
                  </span>
                ) : (
                  <span className="badge badge-muted">
                    {item.alert.is_enabled ? 'Ожидание' : 'Отключён'}
                  </span>
                )}
              </div>

              {item.triggered && (
                <div className="alert-banner alert-success" style={{ marginBottom: '0.75rem' }}>
                  {translateTriggerReason(item.trigger_reason)}
                </div>
              )}

              <div className="form-grid" style={{ gap: '0.35rem', marginBottom: '0.75rem' }}>
                <div>
                  <span className="muted">Рейс: </span>
                  <strong>{formatDate(item.alert.depart_date)}</strong>
                  {!item.expired && <span className="muted"> · до вылета {item.days_to_departure} дн.</span>}
                </div>
                <div>
                  <span className="muted">Период прогноза: </span>
                  <strong>
                    {item.expired
                      ? `${item.alert.horizon_days} дн.`
                      : describeWindow(item.alert.horizon_days, item.effective_horizon_days)}
                  </strong>
                </div>
                <div>
                  <span className="muted">Порог вероятности: </span>
                  <strong>{formatProbability(item.alert.min_probability)}</strong>
                </div>
                <div>
                  <span className="muted">Целевая цена: </span>
                  <strong>
                    {item.alert.target_price
                      ? formatPrice(item.alert.target_price, item.latest_price?.currency || 'RUB')
                      : 'Не задана'}
                  </strong>
                </div>
                {item.latest_price && (
                  <div>
                    <span className="muted">Текущая лучшая цена: </span>
                    <strong>{formatPrice(item.latest_price.price, item.latest_price.currency)}</strong>
                  </div>
                )}
              </div>

              <ProbabilityBadge prediction={item.latest_prediction} />

              <div className="card-actions">
                <Link
                  to={`/tickets/${item.route.route_id}?date=${dateKey(item.alert.depart_date)}&horizon=${item.alert.horizon_days}`}
                  className="btn btn-secondary btn-sm"
                >
                  К маршруту
                </Link>
                <button
                  type="button"
                  className="btn btn-secondary btn-sm"
                  onClick={() => handleToggle(item)}
                >
                  {item.alert.is_enabled ? 'Пауза' : 'Включить'}
                </button>
                <button
                  type="button"
                  className="btn btn-danger btn-sm"
                  onClick={() => handleDelete(item)}
                  aria-label="Удалить алерт"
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
