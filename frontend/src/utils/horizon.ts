/** Horizons (days) the ML service has a dedicated model for. Keep in sync with ALLOWED_HORIZON_DAYS. */
export const HORIZON_OPTIONS = [7, 14, 30, 60] as const;
export const DEFAULT_HORIZON = 60;

/** `2027-01-15T00:00:00Z` -> `2027-01-15` (all dates in the system are UTC calendar days). */
export function dateKey(iso: string): string {
  return iso.slice(0, 10);
}

const DAY_MS = 24 * 60 * 60 * 1000;

function utcMidnight(key: string): number {
  const [y, m, d] = key.split('-').map(Number);
  return Date.UTC(y, m - 1, d);
}

/** Whole calendar days from today (UTC) to the departure date; 0 = today, negative = already left. */
export function daysUntil(departDate: string, now: Date = new Date()): number {
  const today = Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate());
  return Math.round((utcMidnight(dateKey(departDate)) - today) / DAY_MS);
}

/**
 * Real observation window. It never extends past the departure date ("early stopping"):
 * a 60-day request for a flight leaving in 31 days is observed for 31 days only.
 */
export function effectiveHorizon(requestedDays: number, daysToDeparture: number): number {
  return Math.min(requestedDays, daysToDeparture);
}

export function isHorizonOption(value: number): value is (typeof HORIZON_OPTIONS)[number] {
  return (HORIZON_OPTIONS as readonly number[]).includes(value);
}

/** Human readable window: "31 дн. (запрошено 60)" or just "30 дн.". */
export function describeWindow(requested: number, effective: number): string {
  return effective < requested ? `${effective} дн. (запрошено ${requested})` : `${requested} дн.`;
}
