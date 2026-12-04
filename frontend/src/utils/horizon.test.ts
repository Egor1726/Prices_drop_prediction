import { describe, expect, it } from 'vitest';
import { dateKey, daysUntil, describeWindow, effectiveHorizon, isHorizonOption } from './horizon';

describe('horizon helpers', () => {
  const now = new Date('2026-12-03T22:30:00Z');

  it('counts whole UTC calendar days to departure', () => {
    expect(daysUntil('2026-12-04', now)).toBe(1);
    expect(daysUntil('2027-01-03T00:00:00Z', now)).toBe(31);
    expect(daysUntil('2026-12-03', now)).toBe(0);
    expect(daysUntil('2026-12-01', now)).toBe(-2);
  });

  it('cuts the window at the departure date (early stopping)', () => {
    expect(effectiveHorizon(60, 31)).toBe(31);
    expect(effectiveHorizon(7, 31)).toBe(7);
    expect(effectiveHorizon(14, 14)).toBe(14);
  });

  it('accepts only horizons that have a model', () => {
    expect([7, 14, 30, 60].every(isHorizonOption)).toBe(true);
    expect([1, 90, 365].some(isHorizonOption)).toBe(false);
  });

  it('normalizes API dates and describes the window', () => {
    expect(dateKey('2027-01-15T00:00:00Z')).toBe('2027-01-15');
    expect(describeWindow(60, 31)).toBe('31 дн. (запрошено 60)');
    expect(describeWindow(30, 30)).toBe('30 дн.');
  });
});
