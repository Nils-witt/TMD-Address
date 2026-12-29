import type { DeleteEntityStats, DeleteResult } from '../../api/types';

type Rows = Pick<DeleteResult, 'streets' | 'houseNumbers' | 'geoObjects'>;

const KINDS: { key: keyof Rows; one: string; many: string }[] = [
  { key: 'streets', one: 'street', many: 'streets' },
  { key: 'houseNumbers', one: 'house number', many: 'house numbers' },
  { key: 'geoObjects', one: 'geo object', many: 'geo objects' },
];

/** How many rows of every kind were deleted or kept, e.g. "1 street, 20 house
 * numbers and 0 geo objects". */
export function countRows(rows: Rows, count: keyof DeleteEntityStats): string {
  const [streets, houseNumbers, geoObjects] = KINDS.map(({ key, one, many }) => {
    const n = rows[key][count];
    return `${n.toLocaleString()} ${n === 1 ? one : many}`;
  });
  return `${streets}, ${houseNumbers} and ${geoObjects}`;
}

export function totalRows(rows: Rows, count: keyof DeleteEntityStats): number {
  return KINDS.reduce((sum, { key }) => sum + rows[key][count], 0);
}
