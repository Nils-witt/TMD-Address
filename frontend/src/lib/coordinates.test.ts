import { describe, expect, it } from 'vitest';
import { parseCoordinates } from './coordinates';

describe('parseCoordinates', () => {
  it('reads decimal points and commas, around spaces', () => {
    expect(parseCoordinates(' 52.52 ', '13,405')).toEqual({ latitude: 52.52, longitude: 13.405 });
    expect(parseCoordinates('-90', '180')).toEqual({ latitude: -90, longitude: 180 });
  });

  it.each([
    ['', '13'],
    ['52', ' '],
    ['north', '13'],
    ['52', 'Infinity'],
    ['90.1', '13'],
    ['52', '-180.5'],
  ])('refuses %j, %j', (latitude, longitude) => {
    expect(parseCoordinates(latitude, longitude)).toBeNull();
  });
});
