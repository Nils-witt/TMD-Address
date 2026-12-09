import { describe, expect, it } from 'vitest';
import type { EntityStats, SyncStats } from '../../api/types';
import { summary, totals } from './collectorFormat';

function stats(s: Partial<EntityStats>): EntityStats {
  return {
    created: 0,
    updated: 0,
    unchanged: 0,
    adopted: 0,
    deleted: 0,
    released: 0,
    skipped: 0,
    conflicts: 0,
    ...s,
  };
}

const run: SyncStats = {
  streets: stats({ created: 2, updated: 1, skipped: 1 }),
  houseNumbers: stats({ created: 5, adopted: 2, deleted: 3 }),
  geoObjects: stats({ conflicts: 2, unchanged: 7 }),
};

describe('totals', () => {
  it('counts adopted rows as updated and skipped and conflicting rows as problems', () => {
    expect(totals(run)).toEqual({ created: 7, updated: 3, deleted: 3, problems: 3 });
  });
});

describe('summary', () => {
  it('says what a run did in one line', () => {
    expect(summary(run)).toBe('7 created, 3 updated, 3 deleted, 3 skipped or in conflict');
  });
});
