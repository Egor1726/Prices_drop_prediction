import type {
  Airport,
  AlertStatus,
  AvailableDatesResponse,
  AuthTokens,
  Prediction,
  TicketDetails,
  TicketsListResponse,
  TrackedRoute,
  User,
  WatchlistAlert,
} from '../types/api';

const ACCESS_TOKEN_KEY = 'skydrop_access_token';
const REFRESH_TOKEN_KEY = 'skydrop_refresh_token';

const API_BASE = (import.meta.env.VITE_API_BASE_URL || '').replace(/\/+$/, '');

export class ApiError extends Error {
  readonly status: number;
  constructor(status: number, message: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
  }
}

export function getStoredTokens(): { accessToken: string | null; refreshToken: string | null } {
  return {
    accessToken: localStorage.getItem(ACCESS_TOKEN_KEY),
    refreshToken: localStorage.getItem(REFRESH_TOKEN_KEY),
  };
}

export function storeTokens(accessToken: string, refreshToken: string): void {
  localStorage.setItem(ACCESS_TOKEN_KEY, accessToken);
  localStorage.setItem(REFRESH_TOKEN_KEY, refreshToken);
}

export function clearStoredTokens(): void {
  localStorage.removeItem(ACCESS_TOKEN_KEY);
  localStorage.removeItem(REFRESH_TOKEN_KEY);
}

let refreshInFlight: Promise<string | null> | null = null;

async function refreshAccessToken(): Promise<string | null> {
  if (refreshInFlight) {
    return refreshInFlight;
  }
  refreshInFlight = (async () => {
    const { refreshToken } = getStoredTokens();
    if (!refreshToken) {
      clearStoredTokens();
      return null;
    }
    try {
      const resp = await fetch(`${API_BASE}/api/v1/auth/refresh`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ refresh_token: refreshToken }),
      });
      if (!resp.ok) {
        clearStoredTokens();
        return null;
      }
      const data = (await resp.json()) as AuthTokens;
      storeTokens(data.access_token, data.refresh_token);
      return data.access_token;
    } catch {
      return null;
    } finally {
      refreshInFlight = null;
    }
  })();
  return refreshInFlight;
}

async function request<T>(
  path: string,
  options: RequestInit = {},
  requiresAuth = true,
): Promise<T> {
  const headers = new Headers(options.headers);
  if (options.body && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }
  if (requiresAuth) {
    const { accessToken } = getStoredTokens();
    if (accessToken) {
      headers.set('Authorization', `Bearer ${accessToken}`);
    }
  }

  let response = await fetch(`${API_BASE}${path}`, { ...options, headers });

  if (response.status === 401 && requiresAuth) {
    const nextToken = await refreshAccessToken();
    if (nextToken) {
      headers.set('Authorization', `Bearer ${nextToken}`);
      response = await fetch(`${API_BASE}${path}`, { ...options, headers });
    }
  }

  const text = await response.text();
  let parsed: unknown = null;
  if (text) {
    try {
      parsed = JSON.parse(text);
    } catch {
      parsed = null;
    }
  }

  if (!response.ok) {
    const msg =
      parsed && typeof parsed === 'object' && 'error' in parsed && typeof (parsed as { error: unknown }).error === 'string'
        ? (parsed as { error: string }).error
        : `HTTP ${response.status}`;
    throw new ApiError(response.status, msg);
  }

  return parsed as T;
}

export const apiClient = {
  register(payload: { email: string; password: string; full_name: string }) {
    return request<AuthTokens>('/api/v1/auth/register', {
      method: 'POST',
      body: JSON.stringify(payload),
    }, false);
  },

  login(payload: { email: string; password: string }) {
    return request<AuthTokens>('/api/v1/auth/login', {
      method: 'POST',
      body: JSON.stringify(payload),
    }, false);
  },

  logout(refreshToken: string) {
    return request<{ status: string }>('/api/v1/auth/logout', {
      method: 'POST',
      body: JSON.stringify({ refresh_token: refreshToken }),
    }, false);
  },

  getAccount() {
    return request<{ user: User }>('/api/v1/account');
  },

  updateAccount(fullName: string) {
    return request<{ user: User }>('/api/v1/account', {
      method: 'PATCH',
      body: JSON.stringify({ full_name: fullName }),
    });
  },

  changePassword(currentPassword: string, newPassword: string) {
    return request<{ status: string }>('/api/v1/account/password', {
      method: 'POST',
      body: JSON.stringify({ current_password: currentPassword, new_password: newPassword }),
    });
  },

  listAirports() {
    return request<{ airports: Airport[] }>('/api/v1/airports');
  },

  listTickets() {
    return request<TicketsListResponse>('/api/v1/tickets');
  },

  createRoute(origin: string, destination: string) {
    return request<{ route: TrackedRoute }>('/api/v1/tickets', {
      method: 'POST',
      body: JSON.stringify({ origin, destination }),
    });
  },

  /**
   * Route details. With `departDate` (YYYY-MM-DD) everything is about that one flight: its price history,
   * the cheapest offer and the prediction for (departDate, horizonDays).
   */
  getTicketDetails(routeId: number, historyLimit = 60, horizonDays?: number, departDate?: string, stops?: number) {
    const params = new URLSearchParams({ history_limit: String(historyLimit) });
    if (horizonDays !== undefined && horizonDays > 0) {
      params.set('horizon_days', String(horizonDays));
    }
    if (departDate) {
      params.set('depart_date', departDate);
    }
    if (stops !== undefined) {
      params.set('stops', String(stops));
    }
    return request<TicketDetails>(`/api/v1/tickets/${routeId}?${params.toString()}`);
  },

  getAvailableDates(routeId: number) {
    return request<AvailableDatesResponse>(`/api/v1/tickets/${routeId}/available-dates`);
  },

  deleteRoute(routeId: number) {
    return request<{ status: string }>(`/api/v1/tickets/${routeId}`, {
      method: 'DELETE',
    });
  },

  /** Predicts a price drop for ONE flight: the cheapest offer of `departDate` (or the given stops variant). */
  refreshPrediction(routeId: number, payload: { departDate: string; horizonDays: number; stops?: number }) {
    return request<{ prediction: Prediction }>(`/api/v1/tickets/${routeId}/prediction/refresh`, {
      method: 'POST',
      body: JSON.stringify({
        depart_date: payload.departDate,
        horizon_days: payload.horizonDays,
        ...(payload.stops !== undefined ? { stops: payload.stops } : {}),
      }),
    });
  },

  listAlerts() {
    return request<{ alerts: AlertStatus[] }>('/api/v1/alerts');
  },

  upsertAlert(
    routeId: number,
    payload: {
      depart_date: string;
      horizon_days: number;
      target_price?: number | null;
      min_probability: number;
      is_enabled: boolean;
    },
  ) {
    return request<{ alert: WatchlistAlert }>(`/api/v1/alerts/${routeId}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    });
  },

  deleteAlert(routeId: number, departDate: string, horizonDays: number) {
    const params = new URLSearchParams({ depart_date: departDate, horizon_days: String(horizonDays) });
    return request<{ status: string }>(`/api/v1/alerts/${routeId}?${params.toString()}`, {
      method: 'DELETE',
    });
  },
};
