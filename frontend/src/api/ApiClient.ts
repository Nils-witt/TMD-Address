// The one place that talks to the tmd-address HTTP API. It owns:
//   - request plumbing (auth header, JSON bodies, error mapping). On a 401 it
//     first asks for the session to be renewed (see
//     ApiClientOptions.refreshSession) and retries the request once; only if
//     that fails is the session reported as expired,
//   - one typed method per endpoint, so callers never build URLs or
//     serialize bodies themselves.
// The session itself (the OIDC user and its tokens) belongs to the
// AuthProvider; the client only reads it through the options below.

import type {
  APIToken,
  APITokenInput,
  Collector,
  CollectorRun,
  CollectorSettingsInput,
  CreatedAPIToken,
  DeleteResult,
  District,
  ExportFile,
  GeoObject,
  GeoObjectFilter,
  GeoObjectInput,
  HouseNumber,
  HouseNumberFilter,
  HouseNumberInput,
  ImportOptions,
  ImportResult,
  SourceFilter,
  Street,
  StreetFilter,
  StreetInput,
  UIConfig,
} from './types';

/** The subprotocol of /api/collector-events, and the prefix of the one that
 * carries the bearer token (see the OpenAPI spec). */
const EVENTS_PROTOCOL = 'address-serv.v1';
const TOKEN_PROTOCOL_PREFIX = 'bearer.';

/** Close code of /api/collector-events once the token it was opened with
 * expires, or a client certificate is due for another check; reconnecting
 * picks up the renewed token. */
export const EVENTS_CLOSE_TOKEN_EXPIRED = 4001;

export class ApiError extends Error {
  /** HTTP status of the failed response; 0 if there was none. */
  readonly status: number;

  constructor(message: string, status = 0) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
  }
}

export interface ApiClientOptions {
  /** The current bearer token. Read on every request, so a renewed token is
   * picked up without recreating the client. */
  getToken: () => string | null;
  /** Renews the session after a 401. Resolves true if a new token is in
   * place, false if the session can't be renewed; rejects on a transient
   * failure (offline), which leaves the session alone. */
  refreshSession?: () => Promise<boolean>;
  /** Called when the server rejects the session and it can't be renewed. */
  onSessionExpired?: () => void;
}

/** The API answers errors as `{"error": "..."}`, the token routes (tmd-kit)
 * as RFC 9457 problems with a `detail`; fall back to the raw text. */
async function errorText(res: Response): Promise<string> {
  const text = await res.text();
  try {
    const body = JSON.parse(text) as { error?: unknown; detail?: unknown };
    if (typeof body.error === 'string' && body.error) return body.error;
    if (typeof body.detail === 'string' && body.detail) return body.detail;
  } catch {
    // Not JSON; use the text as is.
  }
  return text || `request failed with status ${res.status}`;
}

function withQuery(path: string, params: Record<string, string | undefined>): string {
  const query = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value?.trim()) query.set(key, value.trim());
  }
  const qs = query.toString();
  return qs ? `${path}?${qs}` : path;
}

/** The manual and collector parameters of /api/export, /api/import and
 * /api/data; none for a filter covering every row. */
function sourceQuery(filter: SourceFilter): URLSearchParams {
  const query = new URLSearchParams();
  if (filter.manual) query.set('manual', 'true');
  for (const id of filter.collectors) query.append('collector', id);
  return query;
}

/** The file name of a Content-Disposition header, or `fallback`. */
function attachmentName(header: string | null, fallback: string): string {
  const match = header?.match(/filename="([^"]+)"/);
  return match?.[1] ?? fallback;
}

/** GET /ui-config, the only call made before an ApiClient (and a session) exists. */
export async function fetchUIConfig(): Promise<UIConfig> {
  const res = await fetch('/ui-config');
  if (!res.ok) throw new ApiError(await errorText(res), res.status);
  return (await res.json()) as UIConfig;
}

/** Whether the server takes the browser's client certificate for a sign-in:
 * for the user `username`, for no user it knows, or not at all (no
 * certificate, or no proxy that verifies one). */
export type CertificateProbe =
  { status: 'accepted'; username: string } | { status: 'unknown' } | { status: 'none' };

/** Asks the server who a request without a token comes from. Rejects if it
 * can't tell. */
export async function probeCertificate(): Promise<CertificateProbe> {
  const res = await fetch('/api/me', { cache: 'no-store' });
  if (res.ok) {
    const { name } = (await res.json()) as { name: string };
    return { status: 'accepted', username: name };
  }
  const text = await errorText(res);
  if (res.status !== 401) throw new ApiError(text, res.status);
  // The server's words for a certificate that names no user
  // (delivery/http/certificate.go).
  return { status: text === 'unknown client certificate user' ? 'unknown' : 'none' };
}

export class ApiClient {
  private options: ApiClientOptions;

  constructor(options: ApiClientOptions) {
    this.options = options;
  }

  // ---- request plumbing --------------------------------------------------

  private fetchAuthorized(path: string, options: RequestInit, token: string | null) {
    const headers = new Headers(options.headers);
    if (token) headers.set('Authorization', 'Bearer ' + token);
    return fetch(path, { ...options, headers });
  }

  /** After a 401 for a request sent with `sentToken`: whether it is worth
   * retrying, i.e. the token was already renewed meanwhile by another
   * request, or renewing it now succeeds. Rejects if renewing failed
   * transiently (offline). Once the token is gone it isn't: without one, the
   * retry could act as the client certificate's user. */
  private async tokenRenewedSince(sentToken: string | null): Promise<boolean> {
    const current = this.options.getToken();
    if (current !== sentToken) return current !== null;
    return (await this.options.refreshSession?.()) ?? false;
  }

  /** Reports the session of a request refused with `sentToken` as expired,
   * unless it has already ended and another one may have taken its place. */
  private reportExpired(sentToken: string | null) {
    if (this.options.getToken() === sentToken) this.options.onSessionExpired?.();
  }

  /** Attaches the bearer token; on a 401 renews the session and retries once,
   * and if that isn't possible reports the session as expired. Throws an
   * ApiError carrying the server's message and status on any other non-OK. */
  private async request(path: string, options: RequestInit = {}): Promise<Response> {
    let sentToken = this.options.getToken();
    let res = await this.fetchAuthorized(path, options, sentToken);

    if (res.status === 401 && (await this.tokenRenewedSince(sentToken))) {
      sentToken = this.options.getToken();
      res = await this.fetchAuthorized(path, options, sentToken);
    }

    if (res.status === 401) {
      this.reportExpired(sentToken);
      throw new ApiError('unauthorized', 401);
    }

    if (!res.ok) {
      throw new ApiError(await errorText(res), res.status);
    }

    return res;
  }

  private async getJson<T>(path: string): Promise<T> {
    const res = await this.request(path);
    return (await res.json()) as T;
  }

  private async sendJsonForJson<T>(path: string, method: string, body: unknown): Promise<T> {
    const res = await this.request(path, {
      method,
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    return (await res.json()) as T;
  }

  private async del(path: string): Promise<void> {
    await this.request(path, { method: 'DELETE' });
  }

  // ---- streets -----------------------------------------------------------

  listStreets(filter: StreetFilter = {}): Promise<Street[]> {
    return this.getJson(withQuery('/api/streets', { ...filter }));
  }

  getStreet(streetId: string): Promise<Street> {
    return this.getJson(`/api/streets/${encodeURIComponent(streetId)}`);
  }

  createStreet(input: StreetInput): Promise<Street> {
    return this.sendJsonForJson('/api/streets', 'POST', input);
  }

  updateStreet(streetId: string, input: StreetInput): Promise<Street> {
    return this.sendJsonForJson(`/api/streets/${encodeURIComponent(streetId)}`, 'PUT', input);
  }

  /** Also deletes the street's house numbers and geo objects (the database
   * cascades). */
  deleteStreet(streetId: string): Promise<void> {
    return this.del(`/api/streets/${encodeURIComponent(streetId)}`);
  }

  listCities(): Promise<string[]> {
    return this.getJson('/api/cities');
  }

  listDistricts(city: string): Promise<District[]> {
    return this.getJson(withQuery('/api/districts', { city }));
  }

  // ---- house numbers -----------------------------------------------------

  listHouseNumbers(filter: HouseNumberFilter = {}): Promise<HouseNumber[]> {
    return this.getJson(withQuery('/api/house-numbers', { ...filter }));
  }

  createHouseNumber(input: HouseNumberInput): Promise<HouseNumber> {
    return this.sendJsonForJson('/api/house-numbers', 'POST', input);
  }

  updateHouseNumber(id: string, input: HouseNumberInput): Promise<HouseNumber> {
    return this.sendJsonForJson(`/api/house-numbers/${encodeURIComponent(id)}`, 'PUT', input);
  }

  /** Geo objects at the house number stay on its street, without it. */
  deleteHouseNumber(id: string): Promise<void> {
    return this.del(`/api/house-numbers/${encodeURIComponent(id)}`);
  }

  // ---- geo objects -------------------------------------------------------

  listGeoObjects(filter: GeoObjectFilter = {}): Promise<GeoObject[]> {
    return this.getJson(withQuery('/api/geo-objects', { ...filter }));
  }

  createGeoObject(input: GeoObjectInput): Promise<GeoObject> {
    return this.sendJsonForJson('/api/geo-objects', 'POST', input);
  }

  updateGeoObject(id: string, input: GeoObjectInput): Promise<GeoObject> {
    return this.sendJsonForJson(`/api/geo-objects/${encodeURIComponent(id)}`, 'PUT', input);
  }

  deleteGeoObject(id: string): Promise<void> {
    return this.del(`/api/geo-objects/${encodeURIComponent(id)}`);
  }

  /** Resolves to the number deleted; IDs that no longer exist are skipped. */
  async deleteGeoObjects(ids: string[]): Promise<number> {
    const { deleted } = await this.sendJsonForJson<{ deleted: number }>(
      '/api/geo-objects/bulk-delete',
      'POST',
      { ids },
    );
    return deleted;
  }

  // ---- export, import and deletion by source ------------------------------

  async exportData(filter: SourceFilter): Promise<ExportFile> {
    const qs = sourceQuery(filter).toString();
    const res = await this.request(qs ? `/api/export?${qs}` : '/api/export');
    const filename = attachmentName(
      res.headers.get('Content-Disposition'),
      'address-serv-export.json',
    );
    return { blob: await res.blob(), filename };
  }

  /** Sends `file`, an export document, as is: the server validates it, so a
   * large file isn't parsed in the browser. */
  async importData(file: Blob, options: ImportOptions): Promise<ImportResult> {
    const query = sourceQuery(options.filter);
    query.set('mode', options.mode);
    if (options.dryRun) query.set('dryRun', 'true');
    const res = await this.request(`/api/import?${query.toString()}`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: file,
    });
    return (await res.json()) as ImportResult;
  }

  /** Deletes the rows of the sources in `filter`, which must name one. */
  async deleteData(filter: SourceFilter, dryRun: boolean): Promise<DeleteResult> {
    const query = sourceQuery(filter);
    if (dryRun) query.set('dryRun', 'true');
    const res = await this.request(`/api/data?${query.toString()}`, { method: 'DELETE' });
    return (await res.json()) as DeleteResult;
  }

  // ---- API tokens --------------------------------------------------------

  async listAPITokens(): Promise<APIToken[]> {
    const { tokens } = await this.getJson<{ tokens: APIToken[] }>('/api/tokens');
    return tokens;
  }

  /** The returned secret can't be fetched again. */
  createAPIToken(input: APITokenInput): Promise<CreatedAPIToken> {
    return this.sendJsonForJson('/api/tokens', 'POST', input);
  }

  deleteAPIToken(id: string): Promise<void> {
    return this.del(`/api/tokens/${encodeURIComponent(id)}`);
  }

  // ---- collectors (need the admin group; 403 otherwise) -------------------

  listCollectors(): Promise<Collector[]> {
    return this.getJson('/api/collectors');
  }

  /** Rescans the collectors folder; resolves to every known collector. */
  async reloadCollectors(): Promise<Collector[]> {
    const res = await this.request('/api/collectors/reload', { method: 'POST' });
    return (await res.json()) as Collector[];
  }

  updateCollectorSettings(id: string, input: CollectorSettingsInput): Promise<Collector> {
    return this.sendJsonForJson(`/api/collectors/${encodeURIComponent(id)}/settings`, 'PUT', input);
  }

  /** Sets the cron expression that starts runs; empty removes it. */
  updateCollectorSchedule(id: string, schedule: string): Promise<Collector> {
    return this.sendJsonForJson(`/api/collectors/${encodeURIComponent(id)}/schedule`, 'PUT', {
      schedule,
    });
  }

  /** Hides the collector's rows from lookups for everyone, or shows them again. */
  updateCollectorVisibility(id: string, hidden: boolean): Promise<Collector> {
    return this.sendJsonForJson(`/api/collectors/${encodeURIComponent(id)}/visibility`, 'PUT', {
      hidden,
    });
  }

  /** Only for missing or invalid collectors. Their rows become manual ones,
   * unless `deleteData` is set. */
  deleteCollector(id: string, deleteData: boolean): Promise<void> {
    return this.del(
      withQuery(`/api/collectors/${encodeURIComponent(id)}`, {
        deleteData: deleteData ? 'true' : undefined,
      }),
    );
  }

  /** Resolves to the run, which keeps going in the background. */
  async startCollectorRun(id: string): Promise<CollectorRun> {
    const res = await this.request(`/api/collectors/${encodeURIComponent(id)}/runs`, {
      method: 'POST',
    });
    return (await res.json()) as CollectorRun;
  }

  /** Newest first, without issues and logs. */
  listCollectorRuns(id: string): Promise<CollectorRun[]> {
    return this.getJson(
      withQuery(`/api/collectors/${encodeURIComponent(id)}/runs`, { limit: '50' }),
    );
  }

  getCollectorRun(runId: string): Promise<CollectorRun> {
    return this.getJson(`/api/collector-runs/${encodeURIComponent(runId)}`);
  }

  async cancelCollectorRun(runId: string): Promise<void> {
    await this.request(`/api/collector-runs/${encodeURIComponent(runId)}/cancel`, {
      method: 'POST',
    });
  }

  /** Opens the WebSocket of run updates; each message is a CollectorRunEvent.
   * A WebSocket can't carry an Authorization header, so the token goes as a
   * subprotocol next to the one the server picks. */
  openCollectorEvents(): WebSocket {
    const url = new URL('/api/collector-events', window.location.href);
    url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
    const token = this.options.getToken();
    return new WebSocket(url, [EVENTS_PROTOCOL, ...(token ? [TOKEN_PROTOCOL_PREFIX + token] : [])]);
  }
}
