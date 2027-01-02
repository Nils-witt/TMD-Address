import { describe, expect, it } from 'vitest';
import { allowedLifetimes, fmtMaxLifetime } from './tokenLifetime';

const DAY = 86400;

describe('allowedLifetimes', () => {
  it('leaves the maximum itself to the server', () => {
    expect(allowedLifetimes([30, 90, 365, 0], null)).toEqual([30, 90, 365, 0]);
    expect(allowedLifetimes([30, 90, 365, 0], 365 * DAY)).toEqual([30, 90, 0]);
    expect(allowedLifetimes([30, 90, 365, 0], DAY)).toEqual([0]);
  });
});

describe('fmtMaxLifetime', () => {
  it('uses whole days, or hours below one', () => {
    expect(fmtMaxLifetime(365 * DAY)).toBe('365 days');
    expect(fmtMaxLifetime(DAY)).toBe('1 day');
    expect(fmtMaxLifetime(2 * 3600)).toBe('2 hours');
  });
});
