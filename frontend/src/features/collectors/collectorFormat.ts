import type { ChipProps } from '@mui/material';
import type {
  SyncIssue,
  CollectorRun,
  CollectorStatus,
  EntityStats,
  IssueKind,
  RunStatus,
  SyncStats,
} from '../../api/types';

export const collectorStatusColor: Record<CollectorStatus, ChipProps['color']> = {
  ok: 'success',
  invalid: 'error',
  missing: 'warning',
};

export const collectorStatusLabel: Record<CollectorStatus, string> = {
  ok: 'Ready',
  invalid: 'Invalid',
  missing: 'Missing',
};

export const runStatusLabel: Record<RunStatus, string> = {
  running: 'Running',
  succeeded: 'Succeeded',
  failed: 'Failed',
  cancelled: 'Cancelled',
};

export const runPhaseLabel: Record<NonNullable<CollectorRun['phase']>, string> = {
  collecting: 'collecting',
  applying: 'applying',
};

export const statLabel: Record<keyof EntityStats, string> = {
  created: 'Created',
  updated: 'Updated',
  unchanged: 'Unchanged',
  adopted: 'Adopted',
  deleted: 'Deleted',
  released: 'Released',
  skipped: 'Skipped',
  conflicts: 'Conflicts',
};

export const entityLabel: Record<keyof SyncStats | SyncIssue['entity'], string> = {
  streets: 'Streets',
  houseNumbers: 'House numbers',
  geoObjects: 'Geo objects',
  address: 'Address',
  geoObject: 'Geo object',
  street: 'Street',
  houseNumber: 'House number',
};

export const issueKindLabel: Record<IssueKind, string> = {
  skipped: 'Skipped',
  conflict: 'Conflict',
  adopted: 'Adopted',
  released: 'Released',
};

export const runStatusColor: Record<RunStatus, ChipProps['color']> = {
  running: 'info',
  succeeded: 'success',
  failed: 'error',
  cancelled: 'default',
};

/** Sums of what a run did across streets, house numbers and geo objects. */
export function totals(stats: SyncStats) {
  const all = [stats.streets, stats.houseNumbers, stats.geoObjects];
  const sum = (key: keyof SyncStats['streets']) => all.reduce((n, s) => n + s[key], 0);
  return {
    created: sum('created'),
    updated: sum('updated') + sum('adopted'),
    deleted: sum('deleted'),
    problems: sum('skipped') + sum('conflicts'),
  };
}

/** What a run did, in one line. */
export function summary(stats: SyncStats): string {
  const t = totals(stats);
  return `${t.created} created, ${t.updated} updated, ${t.deleted} deleted, ${t.problems} skipped or in conflict`;
}
