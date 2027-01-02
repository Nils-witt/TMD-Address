// Mirrors the schemas in internal/delivery/http/openapi.yaml.

export interface StreetInput {
  city: string;
  district: string;
  name: string;
  country: string;
  latitude: number;
  longitude: number;
}

/** Set on rows a collector owns; only its runs may change them, so the API
 * refuses edits and deletes with a 409. */
export interface CollectorOwned {
  collectorId?: string;
}

export interface Street extends StreetInput, CollectorOwned {
  id: string;
  /** The street's ID in its collector's source. */
  externalId?: string;
}

export interface StreetFilter {
  city?: string;
  district?: string;
  name?: string;
  country?: string;
}

export interface District {
  name: string;
  city: string;
}

export interface HouseNumberInput {
  streetId: string;
  number: number;
  numberAddition?: string | null;
  postcode: string;
  latitude: number;
  longitude: number;
}

export interface HouseNumber extends HouseNumberInput, CollectorOwned {
  id: string;
  /** The house number's ID in its collector's source. */
  externalId?: string;
}

export interface HouseNumberFilter {
  streetId?: string;
  /** Exact number, without addition. */
  number?: string;
  /** Postcode prefix. */
  postcode?: string;
  /** Substring of the street name. */
  street?: string;
  city?: string;
  district?: string;
  country?: string;
}

export interface GeoObjectInput {
  name: string;
  group: string;
  streetId: string;
  /** A house number on `streetId`; null or omitted for none. */
  houseNumberId?: string | null;
  /** The object's own position, independent of its street and house number. */
  latitude: number;
  longitude: number;
  /** ID in another system that keeps this object in sync, e.g. tileserve-go.
   * Omitted on update to keep the stored one. */
  externalId?: string | null;
}

export interface GeoObject extends GeoObjectInput, CollectorOwned {
  id: string;
}

export interface GeoObjectFilter {
  /** Substring of the name. */
  name?: string;
  /** Exact group, case-insensitive. */
  group?: string;
  streetId?: string;
  houseNumberId?: string;
  /** Exact external ID. */
  externalId?: string;
  /** Prefix of the external ID. */
  externalIdPrefix?: string;
}

/** POST /api/tokens. The token routes are tmd-kit's, the same in every TMD
 * service, hence snake_case. */
export interface APITokenInput {
  name: string;
  /** RFC 3339; null for as long as the server allows. */
  expires_at: string | null;
}

export interface APIToken {
  id: string;
  name: string;
  /** The token's prefix and last characters, to tell tokens apart. */
  hint: string;
  created_at: string;
  expires_at: string | null;
  /** Approximate: recorded at most once a minute. */
  last_used_at: string | null;
}

/** GET /api/tokens: the caller's tokens, and what applies to a new one. */
export interface APITokenList {
  tokens: APIToken[];
  /** How long a new token may be valid; null without a limit. */
  max_lifetime_seconds: number | null;
  /** The sign-in at the provider is too long ago to create a token. */
  login_required: boolean;
}

/** POST /api/tokens: the only response that carries the secret. */
export interface CreatedAPIToken extends APIToken {
  token: string;
}

/** A plain string for every language, or one string per language code. */
export type LocalizedText = string | Record<string, string>;

export type SettingType = 'string' | 'secret' | 'integer' | 'number' | 'boolean';

export type SettingValue = string | number | boolean;

export interface CollectorSetting {
  key: string;
  label: LocalizedText;
  description?: LocalizedText;
  type: SettingType;
  required?: boolean;
  /** Used when no value is set; never present for secrets. */
  default?: SettingValue;
}

export type CollectorStatus = 'ok' | 'invalid' | 'missing';

export interface Collector {
  /** The executable's filename up to its first dot. */
  id: string;
  path: string;
  status: CollectorStatus;
  /** Why an invalid collector was rejected. */
  error?: string;
  name: string;
  version: string;
  description?: LocalizedText;
  settingsSchema: CollectorSetting[];
  /** Values of the settings that are set, except secrets. */
  settings: Record<string, SettingValue>;
  /** Keys of the secrets that have a value. */
  secretsSet: string[];
  /** The cron expression that starts runs; empty for none. */
  schedule: string;
  /** When the schedule next starts a run; absent without a schedule. */
  nextRunAt?: string;
  /** Whether searches, suggestions and reverse geocoding leave out its rows. */
  hidden: boolean;
  discoveredAt: string;
  updatedAt: string;
  lastRun?: CollectorRun;
}

/** PUT /api/collectors/{id}/settings: absent settings are unset, except
 * secrets, which are kept; null unsets a secret. */
export type CollectorSettingsInput = Record<string, SettingValue | null>;

/** CollectorRun.triggeredBy of runs that a schedule started. */
export const TRIGGERED_BY_SCHEDULE = 'schedule';

export type RunStatus = 'running' | 'succeeded' | 'failed' | 'cancelled';

export interface EntityStats {
  created: number;
  updated: number;
  unchanged: number;
  adopted: number;
  deleted: number;
  released: number;
  skipped: number;
  conflicts: number;
}

export interface SyncStats {
  streets: EntityStats;
  houseNumbers: EntityStats;
  geoObjects: EntityStats;
}

export type IssueKind = 'skipped' | 'conflict' | 'adopted' | 'released';

export interface SyncIssue {
  kind: IssueKind;
  entity: 'address' | 'geoObject' | 'street' | 'houseNumber';
  /** Position of the entry in the collector's addresses or geoObjects. */
  index?: number;
  key: string;
  reason: string;
  rowId?: string;
}

export interface CollectorRun {
  id: string;
  collectorId: string;
  status: RunStatus;
  phase?: 'collecting' | 'applying';
  triggeredBy: string;
  startedAt: string;
  finishedAt?: string;
  exitCode?: number;
  error?: string;
  stats?: SyncStats;
  /** Only on a single run: the first 1000 of each kind. */
  issues?: SyncIssue[];
  /** Only on a single run: the tail of the collector's stderr. */
  log?: string;
}

/** A message on the /api/collector-events WebSocket: the run started,
 * changed phase, saved more of its log, or ended. The run comes without its
 * issues and log. */
export interface CollectorRunEvent {
  type: 'run';
  run: CollectorRun;
}

/** GET /ui-config: served before sign-in. */
export interface UIConfig {
  oidc: {
    issuer: string;
    clientId: string;
    scope: string;
  };
  version: string;
  commit: string;
}

/** Which rows an export, import or deletion covers: manual rows, the rows of
 * the named collectors, or both. Neither set covers every row, which a
 * deletion refuses. */
export interface SourceFilter {
  manual: boolean;
  collectors: string[];
}

/** What an import does with stored manual rows that differ from the file;
 * rows a collector owns are never changed. */
export type ImportMode = 'skip' | 'update';

export interface ImportOptions {
  filter: SourceFilter;
  mode: ImportMode;
  /** Report what the import would do without keeping any change. */
  dryRun: boolean;
}

export interface ImportEntityStats {
  created: number;
  updated: number;
  unchanged: number;
  /** Stored rows that differ from the file and were left as they are. */
  skipped: number;
}

export interface ImportResult {
  dryRun: boolean;
  streets: ImportEntityStats;
  houseNumbers: ImportEntityStats;
  geoObjects: ImportEntityStats;
}

export interface DeleteEntityStats {
  deleted: number;
  /** Chosen rows left as they are, because others depend on them. */
  kept: number;
}

/** What a deletion by source did, or would do in a dry run. */
export interface DeleteResult {
  dryRun: boolean;
  streets: DeleteEntityStats;
  houseNumbers: DeleteEntityStats;
  geoObjects: DeleteEntityStats;
}

/** A downloaded export: the document and the file name the server gave it. */
export interface ExportFile {
  blob: Blob;
  filename: string;
}
