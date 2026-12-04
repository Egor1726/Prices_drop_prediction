import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { AppRoutes } from './App';
import { storeTokens } from './api/client';
import { AuthProvider } from './context/AuthContext';

function renderWithRoute(initialRoute: string) {
  return render(
    <MemoryRouter initialEntries={[initialRoute]}>
      <AuthProvider>
        <AppRoutes />
      </AuthProvider>
    </MemoryRouter>,
  );
}

describe('SkyDrop Frontend MVP flows', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('allows login and renders dashboard with 5/5 MVP route limit indicator', async () => {
    const mockUser = {
      id: '11111111-1111-1111-1111-111111111111',
      email: 'kirill@example.com',
      full_name: 'Kirill Luzin',
      role: 'user',
      is_active: true,
      created_at: '2026-11-28T10:00:00Z',
      updated_at: '2026-11-28T10:00:00Z',
    };

    const fiveTickets = [1, 2, 3, 4, 5].map((n) => ({
      route: {
        route_id: n,
        origin: 'SVO',
        destination: n === 1 ? 'LED' : n === 2 ? 'AER' : n === 3 ? 'KZN' : n === 4 ? 'OVB' : 'MRV',
        is_active: true,
        added_at: '2026-11-28T10:00:00Z',
      },
      latest_price: {
        route_id: n,
        depart_date: '2027-01-15',
        stops: 0,
        price: 8500 + n * 500,
        currency: 'RUB',
        airline: 'Aeroflot',
        observed_date: '2026-11-28',
      },
      latest_prediction: {
        prediction_id: n,
        predicted_at: '2026-11-28T11:00:00Z',
        model_id: 1,
        model_name: 'baseline-v1',
        observed_date: '2026-11-28',
        route_id: n,
        depart_date: '2027-01-15',
        stops: 0,
        price_now: 8500 + n * 500,
        horizon_days: 60,
        effective_horizon_days: 60,
        p_drop: 0.78,
        drop_predicted: true,
      },
    }));

    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input);
        if (url.endsWith('/api/v1/auth/login')) {
          return new Response(
            JSON.stringify({
              access_token: 'acc-1',
              refresh_token: 'ref-1',
              token_type: 'Bearer',
              expires_in: 900,
              user: mockUser,
            }),
            { status: 200, headers: { 'Content-Type': 'application/json' } },
          );
        }
        if (url.endsWith('/api/v1/tickets')) {
          return new Response(
            JSON.stringify({ tickets: fiveTickets, count: 5, max_analyzed_flights: 5 }),
            { status: 200, headers: { 'Content-Type': 'application/json' } },
          );
        }
        if (url.endsWith('/api/v1/airports')) {
          return new Response(
            JSON.stringify({
              airports: [
                { iata_code: 'SVO', name: 'Sheremetyevo', city_code: 'MOW', country_code: 'RU', time_zone: 'UTC', lat: 0, lon: 0 },
                { iata_code: 'LED', name: 'Pulkovo', city_code: 'LED', country_code: 'RU', time_zone: 'UTC', lat: 0, lon: 0 },
              ],
            }),
            { status: 200, headers: { 'Content-Type': 'application/json' } },
          );
        }
        return new Response('{}', { status: 404 });
      }),
    );

    const user = userEvent.setup();
    renderWithRoute('/login');

    await user.type(screen.getByLabelText('Email'), 'kirill@example.com');
    await user.type(screen.getByLabelText('Пароль'), 'SecretPass1');
    await user.click(screen.getByRole('button', { name: 'Войти' }));

    await waitFor(() => {
      expect(screen.getByText('5 / 5 маршрутов в анализе')).toBeInTheDocument();
    });
    expect(screen.getByText(/Достигнут лимит MVP/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Добавить маршрут/ })).toBeDisabled();
    expect(screen.getAllByText(/Падение: 78%/).length).toBe(5);
  });

  it('renders triggered alerts on /alerts page', async () => {
    storeTokens('acc-1', 'ref-1');
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input);
        if (url.endsWith('/api/v1/account')) {
          return new Response(
            JSON.stringify({
              user: {
                id: '11111111-1111-1111-1111-111111111111',
                email: 'kirill@example.com',
                full_name: 'Kirill',
                role: 'user',
                is_active: true,
                created_at: '2026-11-28T10:00:00Z',
                updated_at: '2026-11-28T10:00:00Z',
              },
            }),
            { status: 200, headers: { 'Content-Type': 'application/json' } },
          );
        }
        if (url.endsWith('/api/v1/alerts')) {
          return new Response(
            JSON.stringify({
              alerts: [
                {
                  alert: {
                    id: 'a1',
                    user_id: 'u1',
                    route_id: 1,
                    depart_date: '2027-01-15T00:00:00Z',
                    horizon_days: 60,
                    target_price: 10000,
                    min_probability: 0.7,
                    is_enabled: true,
                    created_at: '2026-11-28T10:00:00Z',
                    updated_at: '2026-11-28T10:00:00Z',
                  },
                  route: {
                    route_id: 1,
                    origin: 'SVO',
                    destination: 'LED',
                    is_active: true,
                    added_at: '2026-11-28T10:00:00Z',
                  },
                  latest_price: {
                    route_id: 1,
                    depart_date: '2027-01-15',
                    stops: 0,
                    price: 8900,
                    currency: 'RUB',
                    airline: 'Aeroflot',
                    observed_date: '2026-11-28',
                  },
                  days_to_departure: 31,
                  effective_horizon_days: 31,
                  expired: false,
                  triggered: true,
                  trigger_reason: 'target_price_reached',
                },
              ],
            }),
            { status: 200, headers: { 'Content-Type': 'application/json' } },
          );
        }
        if (url.endsWith('/api/v1/tickets')) {
          return new Response(
            JSON.stringify({ tickets: [], count: 0, max_analyzed_flights: 5 }),
            { status: 200, headers: { 'Content-Type': 'application/json' } },
          );
        }
        return new Response('{}', { status: 404 });
      }),
    );

    renderWithRoute('/alerts');

    await waitFor(() => {
      expect(screen.getByText('Сработал')).toBeInTheDocument();
    });
    expect(screen.getByText('Достигнута целевая цена')).toBeInTheDocument();
    // the alert is tied to one flight: date + horizon, with the window cut at the departure date
    expect(screen.getByText(/до вылета 31 дн\./)).toBeInTheDocument();
    expect(screen.getByText('31 дн. (запрошено 60)')).toBeInTheDocument();
  });

  describe('flight date picker on /tickets/:id', () => {
    const account = {
      user: {
        id: '11111111-1111-1111-1111-111111111111',
        email: 'kirill@example.com',
        full_name: 'Kirill',
        role: 'user',
        is_active: true,
        created_at: '2026-11-28T10:00:00Z',
        updated_at: '2026-11-28T10:00:00Z',
      },
    };
    const json = (body: unknown) =>
      new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } });

    // a departure 20 days from now, so the 60-day window has to be cut at the departure date
    const departDate = new Date(Date.now() + 20 * 86400000).toISOString().slice(0, 10);
    const prediction = (horizon: number, effective: number) => ({
      prediction_id: 10,
      predicted_at: '2026-11-28T12:00:00Z',
      model_id: 1,
      model_name: 'v1-test',
      observed_date: '2026-11-28',
      route_id: 1,
      depart_date: departDate,
      stops: 0,
      price_now: 8900,
      horizon_days: horizon,
      effective_horizon_days: effective,
      p_drop: 0.72,
      drop_predicted: true,
    });

    function stubBackend() {
      const calls = { refresh: [] as Record<string, unknown>[], details: [] as string[], alerts: [] as Record<string, unknown>[] };
      let latest: ReturnType<typeof prediction> | undefined;
      vi.stubGlobal(
        'fetch',
        vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
          const url = String(input);
          if (url.endsWith('/api/v1/account')) return json(account);
          if (url.endsWith('/api/v1/tickets/1/available-dates')) {
            return json({
              route_id: 1,
              allowed_horizons: [7, 14, 30, 60],
              dates: [
                { depart_date: `${departDate}T00:00:00Z`, stops: 0, min_price: 8900, currency: 'RUB', airline: 'SU', observed_date: '2026-11-28' },
              ],
            });
          }
          if (url.includes('/api/v1/tickets/1/prediction/refresh')) {
            const body = JSON.parse(String(init?.body || '{}'));
            calls.refresh.push(body);
            const horizon = Number(body.horizon_days);
            latest = prediction(horizon, Math.min(horizon, 20));
            return json({ prediction: latest });
          }
          if (url.endsWith('/api/v1/alerts') && init?.method === 'PUT') return json({});
          if (url.includes('/api/v1/alerts/1') && init?.method === 'PUT') {
            calls.alerts.push(JSON.parse(String(init?.body || '{}')));
            return json({ alert: {} });
          }
          if (url.includes('/api/v1/tickets/1')) {
            calls.details.push(url);
            const withDate = url.includes('depart_date=');
            return json({
              route: { route_id: 1, origin: 'SVO', destination: 'LED', is_active: true, added_at: '2026-11-28T10:00:00Z' },
              latest_prices: [],
              latest_prediction: withDate ? latest : undefined,
              price_history: [],
              ...(withDate
                ? {
                    selected_flight: { route_id: 1, depart_date: departDate, stops: 0, price: 8900, currency: 'RUB', airline: 'SU', observed_date: '2026-11-28' },
                    days_to_departure: 20,
                    effective_horizon_days: 20,
                  }
                : {}),
            });
          }
          return new Response('{}', { status: 404 });
        }),
      );
      return calls;
    }

    it('predicts for the picked date and shows the window cut at departure', async () => {
      storeTokens('acc-1', 'ref-1');
      const calls = stubBackend();
      const user = userEvent.setup();
      renderWithRoute('/tickets/1');

      // only the 4 horizons that have a model are offered
      await waitFor(() => expect(screen.getByRole('button', { name: '7 дн.' })).toBeInTheDocument());
      expect(screen.getAllByRole('button', { name: /^(7|14|30|60) дн\.$/ })).toHaveLength(4);
      expect(screen.queryByRole('button', { name: '90 дн.' })).not.toBeInTheDocument();
      // no date yet -> nothing to predict
      expect(screen.getByRole('button', { name: 'Прогноз на 60 дн.' })).toBeDisabled();

      await user.click(await screen.findByRole('button', { name: new RegExp(`^${departDate}, от`) }));
      await waitFor(() => expect(calls.details.some((u) => u.includes(`depart_date=${departDate}`))).toBe(true));
      expect(await screen.findByText(/окно наблюдения сокращено с 60 до 20 дн\./)).toBeInTheDocument();

      await user.click(screen.getByRole('button', { name: 'Прогноз на 60 дн.' }));
      await waitFor(() => expect(calls.refresh).toEqual([{ depart_date: departDate, horizon_days: 60 }]));
      expect(await screen.findByText('20 дн.', { selector: 'strong' })).toBeInTheDocument(); // effective window

      // a shorter horizon fits into the time left: no shortening
      await user.click(screen.getByRole('button', { name: '7 дн.' }));
      expect(screen.queryByText(/окно наблюдения сокращено/)).not.toBeInTheDocument();
      await user.click(screen.getByRole('button', { name: 'Прогноз на 7 дн.' }));
      await waitFor(() => expect(calls.refresh[1]).toEqual({ depart_date: departDate, horizon_days: 7 }));
    });

    it('creates an alert for the picked flight and horizon', async () => {
      storeTokens('acc-1', 'ref-1');
      const calls = stubBackend();
      const user = userEvent.setup();
      renderWithRoute(`/tickets/1?date=${departDate}&horizon=14`);

      await user.click(await screen.findByRole('button', { name: /Следить за рейсом \(14 дн\.\)/ }));
      await waitFor(() =>
        expect(calls.alerts).toEqual([
          { depart_date: departDate, horizon_days: 14, target_price: null, min_probability: 0.7, is_enabled: true },
        ]),
      );
    });
  });

  it('deletes an alert by route, date and horizon', async () => {
    storeTokens('acc-1', 'ref-1');
    const deleteUrls: string[] = [];
    const alert = {
      alert: {
        id: 'a1', user_id: 'u1', route_id: 1, depart_date: '2027-01-15T00:00:00Z', horizon_days: 14,
        min_probability: 0.7, is_enabled: true, created_at: '2026-11-28T10:00:00Z', updated_at: '2026-11-28T10:00:00Z',
      },
      route: { route_id: 1, origin: 'SVO', destination: 'LED', is_active: true, added_at: '2026-11-28T10:00:00Z' },
      days_to_departure: 11, effective_horizon_days: 11, expired: false, triggered: false,
    };
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = String(input);
        const ok = (body: unknown) => new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } });
        if (url.endsWith('/api/v1/account')) {
          return ok({ user: { id: 'u1', email: 'k@example.com', full_name: 'K', role: 'user', is_active: true, created_at: '', updated_at: '' } });
        }
        if (init?.method === 'DELETE') {
          deleteUrls.push(url);
          return ok({ status: 'deleted' });
        }
        if (url.endsWith('/api/v1/alerts')) return ok({ alerts: [alert] });
        if (url.endsWith('/api/v1/tickets')) return ok({ tickets: [], count: 0, max_analyzed_flights: 5 });
        return new Response('{}', { status: 404 });
      }),
    );

    const user = userEvent.setup();
    renderWithRoute('/alerts');
    // 14 requested, 11 days left -> the card shows the shortened window
    expect(await screen.findByText('11 дн. (запрошено 14)')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Удалить алерт' }));
    await waitFor(() => expect(deleteUrls).toHaveLength(1));
    expect(deleteUrls[0]).toContain('/api/v1/alerts/1?depart_date=2027-01-15&horizon_days=14');
  });

  it('marks alerts of departed flights as expired', async () => {
    storeTokens('acc-1', 'ref-1');
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input);
        const ok = (body: unknown) => new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } });
        if (url.endsWith('/api/v1/account')) {
          return ok({ user: { id: 'u1', email: 'k@example.com', full_name: 'K', role: 'user', is_active: true, created_at: '', updated_at: '' } });
        }
        if (url.endsWith('/api/v1/alerts')) {
          return ok({
            alerts: [{
              alert: { id: 'a1', user_id: 'u1', route_id: 1, depart_date: '2026-11-01T00:00:00Z', horizon_days: 7, min_probability: 0.7, is_enabled: true, created_at: '', updated_at: '' },
              route: { route_id: 1, origin: 'SVO', destination: 'LED', is_active: true, added_at: '' },
              days_to_departure: -30, effective_horizon_days: 0, expired: true, triggered: false,
            }],
          });
        }
        if (url.endsWith('/api/v1/tickets')) return ok({ tickets: [], count: 0, max_analyzed_flights: 5 });
        return new Response('{}', { status: 404 });
      }),
    );
    renderWithRoute('/alerts');
    expect(await screen.findByText('Рейс вылетел')).toBeInTheDocument();
  });
});
