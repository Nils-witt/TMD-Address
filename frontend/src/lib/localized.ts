import type { LocalizedText } from '../api/types';

/** The text in `language`, else in English, else in any language there is.
 * The UI is English only, so callers leave `language` out. */
export function localized(text: LocalizedText | undefined, language = 'en'): string {
  if (text === undefined) return '';
  if (typeof text === 'string') return text;
  // split always gives at least one part.
  const base = language.split('-')[0]!;
  return text[base] ?? text.en ?? Object.values(text)[0] ?? '';
}
