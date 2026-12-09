import { describe, expect, it } from 'vitest';
import { localized } from './localized';

describe('localized', () => {
  const text = { en: 'Token', de: 'Schlüssel' };

  it('picks the language without its region', () => {
    expect(localized(text, 'de-DE')).toBe('Schlüssel');
  });

  it('falls back to English, then to any language', () => {
    expect(localized(text, 'fr')).toBe('Token');
    expect(localized({ fr: 'Jeton' }, 'de')).toBe('Jeton');
  });

  it('takes a plain string as is, and nothing as empty', () => {
    expect(localized('Token', 'de')).toBe('Token');
    expect(localized({ de: 'Schlüssel', en: 'Key' })).toBe('Key');
    expect(localized(undefined, 'en')).toBe('');
    expect(localized({}, 'en')).toBe('');
  });
});
