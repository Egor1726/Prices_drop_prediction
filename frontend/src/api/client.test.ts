import { afterEach, describe, expect, it, vi } from 'vitest';
import { apiClient, clearStoredTokens, getStoredTokens, storeTokens } from './client';

describe('apiClient single-flight token refresh', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    clearStoredTokens();
  });

  it('performs only one refresh request when concurrent calls get 401', async () => {
    storeTokens('expired-access', 'valid-refresh');

    let refreshCount = 0;
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.endsWith('/api/v1/auth/refresh')) {
        refreshCount++;
        return new Response(
          JSON.stringify({
            access_token: 'fresh-access',
            refresh_token: 'fresh-refresh',
            token_type: 'Bearer',
            expires_in: 900,
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        );
      }

      const headers = new Headers(init?.headers);
      if (headers.get('Authorization') === 'Bearer expired-access') {
        return new Response(JSON.stringify({ error: 'expired' }), { status: 401 });
      }

      if (url.endsWith('/api/v1/tickets')) {
        return new Response(
          JSON.stringify({ tickets: [], count: 0, max_analyzed_flights: 5 }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        );
      }

      return new Response(JSON.stringify({ airports: [] }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    });

    vi.stubGlobal('fetch', fetchMock);

    const [tickets, airports] = await Promise.all([
      apiClient.listTickets(),
      apiClient.listAirports(),
    ]);

    expect(refreshCount).toBe(1);
    expect(tickets.max_analyzed_flights).toBe(5);
    expect(airports.airports).toEqual([]);
    expect(getStoredTokens()).toEqual({
      accessToken: 'fresh-access',
      refreshToken: 'fresh-refresh',
    });
  });
});
