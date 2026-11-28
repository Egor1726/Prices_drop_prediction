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
  });

  it('requests custom 7-day prediction horizon on /tickets/:id', async () => {
    storeTokens('acc-1', 'ref-1');
    let lastRefreshBody: Record<string, unknown> | null = null;
    let currentHorizon = 60;

    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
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
        if (url.includes('/api/v1/tickets/1/prediction/refresh')) {
          lastRefreshBody = JSON.parse(String(init?.body || '{}'));
          currentHorizon = Number(lastRefreshBody?.horizon_days || 60);
          return new Response(
            JSON.stringify({
              prediction: {
                prediction_id: 10,
                predicted_at: '2026-11-28T12:00:00Z',
                model_id: 1,
                model_name: 'v1-test',
                observed_date: '2026-11-28',
                route_id: 1,
                depart_date: '2027-01-15',
                stops: 0,
                price_now: 8900,
                horizon_days: currentHorizon,
                p_drop: 0.72,
                drop_predicted: true,
              },
            }),
            { status: 200, headers: { 'Content-Type': 'application/json' } },
          );
        }
        if (url.includes('/api/v1/tickets/1')) {
          return new Response(
            JSON.stringify({
              route: {
                route_id: 1,
                origin: 'SVO',
                destination: 'LED',
                is_active: true,
                added_at: '2026-11-28T10:00:00Z',
              },
              latest_prices: [],
              latest_prediction: {
                prediction_id: 10,
                predicted_at: '2026-11-28T12:00:00Z',
                model_id: 1,
                model_name: 'v1-test',
                observed_date: '2026-11-28',
                route_id: 1,
                depart_date: '2027-01-15',
                stops: 0,
                price_now: 8900,
                horizon_days: currentHorizon,
                p_drop: 0.72,
                drop_predicted: true,
              },
              price_history: [],
            }),
            { status: 200, headers: { 'Content-Type': 'application/json' } },
          );
        }
        return new Response('{}', { status: 404 });
      }),
    );

    const user = userEvent.setup();
    renderWithRoute('/tickets/1');

    await waitFor(() => {
      expect(screen.getByRole('button', { name: '7 дн.' })).toBeInTheDocument();
    });

    await user.click(screen.getByRole('button', { name: '7 дн.' }));
    await user.click(screen.getByRole('button', { name: 'Прогноз на 7 дн.' }));

    await waitFor(() => {
      expect(lastRefreshBody).toEqual({ horizon_days: 7 });
    });
    expect(screen.getByText('7 дней')).toBeInTheDocument();
  });
});
