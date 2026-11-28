import { describe, expect, it } from 'vitest';
import { formatProbability, sanitizeExternalURL, translateTriggerReason } from './format';

describe('format utils', () => {
  it('sanitizes external ticket URLs against XSS', () => {
    expect(sanitizeExternalURL('https://aviasales.ru/ticket/123')).toBe('https://aviasales.ru/ticket/123');
    expect(sanitizeExternalURL('http://example.com/flight')).toBe('http://example.com/flight');
    expect(sanitizeExternalURL('javascript:alert(1)')).toBeNull();
    expect(sanitizeExternalURL('data:text/html,<script>alert(1)</script>')).toBeNull();
    expect(sanitizeExternalURL('')).toBeNull();
  });

  it('formats probability and trigger reasons', () => {
    expect(formatProbability(0.84)).toBe('84%');
    expect(translateTriggerReason('target_price_reached')).toBe('Достигнута целевая цена');
    expect(translateTriggerReason('predicted_drop_probability_met')).toBe('Достигнута вероятность падения');
  });
});
