import { describe, expect, it } from 'vitest';
import { documentTitle } from './documentTitle';

describe('documentTitle', () => {
  it.each([
    ['/ui/streets', 'Streets - Address - TMD'],
    ['/ui/streets/', 'Streets - Address - TMD'],
    ['/ui/streets/42', 'Street - Address - TMD'],
    ['/ui/house-numbers', 'House numbers - Address - TMD'],
    ['/ui/callback', 'Login - Address - TMD'],
    ['/ui', 'Address - TMD'],
    ['/ui/unknown', 'Address - TMD'],
  ])('titles %s', (path, title) => {
    expect(documentTitle(path)).toBe(title);
  });
});
