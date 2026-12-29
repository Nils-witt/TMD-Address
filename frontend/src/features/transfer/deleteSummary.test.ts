import { describe, expect, it } from 'vitest';
import { countRows, totalRows } from './deleteSummary';

const rows = {
  streets: { deleted: 1, kept: 2 },
  houseNumbers: { deleted: 20, kept: 1 },
  geoObjects: { deleted: 0, kept: 0 },
};

describe('countRows', () => {
  it('names every kind, in the singular for one', () => {
    expect(countRows(rows, 'deleted')).toBe('1 street, 20 house numbers and 0 geo objects');
    expect(countRows(rows, 'kept')).toBe('2 streets, 1 house number and 0 geo objects');
  });
});

describe('totalRows', () => {
  it('adds up the kinds', () => {
    expect(totalRows(rows, 'deleted')).toBe(21);
    expect(totalRows(rows, 'kept')).toBe(3);
  });
});
