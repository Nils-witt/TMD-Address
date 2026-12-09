import { describe, expect, it } from 'vitest';
import type { HouseNumber } from '../api/types';
import { compareHouseNumbers, formatHouseNumber, formatStreet } from './format';

const house = (number: number, numberAddition?: string) =>
  ({ number, numberAddition }) as HouseNumber;

describe('formatStreet', () => {
  it('names the district and city, which tell equal street names apart', () => {
    expect(formatStreet({ name: 'Hauptstraße', district: 'Mitte', city: 'Berlin' })).toBe(
      'Hauptstraße (Mitte, Berlin)',
    );
  });
});

describe('formatHouseNumber', () => {
  it('appends the addition, if any', () => {
    expect(formatHouseNumber(house(2, 'a'))).toBe('2a');
    expect(formatHouseNumber(house(10))).toBe('10');
  });
});

describe('compareHouseNumbers', () => {
  it('orders by number, then by addition', () => {
    const sorted = [house(10), house(2, 'b'), house(1), house(2), house(2, 'a')]
      .toSorted(compareHouseNumbers)
      .map(formatHouseNumber);

    expect(sorted).toEqual(['1', '2', '2a', '2b', '10']);
  });
});
