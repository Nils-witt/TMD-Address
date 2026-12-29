import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiClient, ApiError, fetchUIConfig, probeCertificate } from './ApiClient';

const json = (body: unknown, status = 200, contentType = 'application/json') =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': contentType } });

/** The Authorization header of each fetch call so far. */
function sentTokens(fetchMock: ReturnType<typeof vi.fn>): (string | null)[] {
  return fetchMock.mock.calls.map(([, init]) =>
    new Headers((init as RequestInit | undefined)?.headers).get('Authorization'),
  );
}

describe('ApiClient', () => {
  let fetchMock: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    fetchMock = vi.fn();
    vi.stubGlobal('fetch', fetchMock);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('sends the current access token as a bearer token', async () => {
    fetchMock.mockResolvedValueOnce(json([]));
    const api = new ApiClient({ getToken: () => 'abc' });

    await api.listCities();

    expect(fetchMock).toHaveBeenCalledWith('/api/cities', expect.anything());
    expect(sentTokens(fetchMock)).toEqual(['Bearer abc']);
  });

  it('sends no Authorization header without a token', async () => {
    fetchMock.mockResolvedValueOnce(json([]));
    const api = new ApiClient({ getToken: () => null });

    await api.listCities();

    expect(sentTokens(fetchMock)).toEqual([null]);
  });

  it('renews the token once after a 401 and retries with the new one', async () => {
    let token = 'old';
    const refreshSession = vi.fn(async () => {
      token = 'new';
      return true;
    });
    const onSessionExpired = vi.fn();
    fetchMock.mockResolvedValueOnce(new Response('', { status: 401 }));
    fetchMock.mockResolvedValueOnce(json(['Berlin']));
    const api = new ApiClient({ getToken: () => token, refreshSession, onSessionExpired });

    await expect(api.listCities()).resolves.toEqual(['Berlin']);

    expect(refreshSession).toHaveBeenCalledOnce();
    expect(onSessionExpired).not.toHaveBeenCalled();
    expect(sentTokens(fetchMock)).toEqual(['Bearer old', 'Bearer new']);
  });

  it('retries without renewing when another request already renewed the token', async () => {
    let token = 'old';
    const refreshSession = vi.fn(async () => true);
    fetchMock.mockImplementationOnce(async () => {
      token = 'renewed elsewhere';
      return new Response('', { status: 401 });
    });
    fetchMock.mockResolvedValueOnce(json([]));
    const api = new ApiClient({ getToken: () => token, refreshSession });

    await api.listCities();

    expect(refreshSession).not.toHaveBeenCalled();
    expect(sentTokens(fetchMock)).toEqual(['Bearer old', 'Bearer renewed elsewhere']);
  });

  it('reports the session as expired when it cannot be renewed', async () => {
    const onSessionExpired = vi.fn();
    fetchMock.mockResolvedValue(new Response('', { status: 401 }));
    const api = new ApiClient({
      getToken: () => 'old',
      refreshSession: async () => false,
      onSessionExpired,
    });

    await expect(api.listCities()).rejects.toEqual(new ApiError('unauthorized', 401));

    expect(onSessionExpired).toHaveBeenCalledOnce();
    expect(fetchMock).toHaveBeenCalledOnce();
  });

  it('reports the session as expired when the retry is refused too', async () => {
    let token = 'old';
    const onSessionExpired = vi.fn();
    fetchMock.mockResolvedValue(new Response('', { status: 401 }));
    const api = new ApiClient({
      getToken: () => token,
      refreshSession: async () => {
        token = 'new';
        return true;
      },
      onSessionExpired,
    });

    await expect(api.listCities()).rejects.toMatchObject({ status: 401 });

    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(onSessionExpired).toHaveBeenCalledOnce();
  });

  it('uses the error of an {"error": …} body as the message', async () => {
    fetchMock.mockResolvedValueOnce(json({ error: 'street not found' }, 404));
    const api = new ApiClient({ getToken: () => 'abc' });

    await expect(api.getStreet('s1')).rejects.toEqual(new ApiError('street not found', 404));
  });

  it("uses an RFC 9457 problem's detail as the message", async () => {
    fetchMock.mockResolvedValueOnce(
      json(
        { title: 'Forbidden', detail: 'tokens need an OIDC sign-in' },
        403,
        'application/problem+json',
      ),
    );
    const api = new ApiClient({ getToken: () => 'abc' });

    await expect(api.listAPITokens()).rejects.toEqual(
      new ApiError('tokens need an OIDC sign-in', 403),
    );
  });

  it('falls back to the body, then to the status', async () => {
    fetchMock.mockResolvedValueOnce(new Response('bad gateway', { status: 502 }));
    fetchMock.mockResolvedValueOnce(new Response('', { status: 500 }));
    const api = new ApiClient({ getToken: () => 'abc' });

    await expect(api.listCities()).rejects.toEqual(new ApiError('bad gateway', 502));
    await expect(api.listCities()).rejects.toEqual(
      new ApiError('request failed with status 500', 500),
    );
  });

  it('leaves blank filter values out of the query and trims the others', async () => {
    fetchMock.mockResolvedValueOnce(json([]));
    const api = new ApiClient({ getToken: () => 'abc' });

    await api.listStreets({ name: ' Haupt ', city: '  ' });

    expect(fetchMock).toHaveBeenCalledWith('/api/streets?name=Haupt', expect.anything());
  });

  it('escapes IDs in the path', async () => {
    fetchMock.mockResolvedValueOnce(json({}));
    const api = new ApiClient({ getToken: () => 'abc' });

    await api.getStreet('a/b');

    expect(fetchMock).toHaveBeenCalledWith('/api/streets/a%2Fb', expect.anything());
  });

  it('exports by source and names the file after Content-Disposition', async () => {
    fetchMock.mockResolvedValueOnce(
      new Response('{}', {
        headers: { 'Content-Disposition': 'attachment; filename="export-2026.json"' },
      }),
    );
    fetchMock.mockResolvedValueOnce(new Response('{}'));
    const api = new ApiClient({ getToken: () => 'abc' });

    const named = await api.exportData({ manual: true, collectors: ['osm', 'city'] });
    const unnamed = await api.exportData({ manual: false, collectors: [] });

    expect(fetchMock.mock.calls.map(([path]) => path)).toEqual([
      '/api/export?manual=true&collector=osm&collector=city',
      '/api/export',
    ]);
    expect(named.filename).toBe('export-2026.json');
    expect(unnamed.filename).toBe('address-serv-export.json');
  });

  it('imports with the mode and dry run in the query', async () => {
    fetchMock.mockResolvedValueOnce(json({}));
    const api = new ApiClient({ getToken: () => 'abc' });

    await api.importData(new Blob(['{}']), {
      filter: { manual: true, collectors: [] },
      mode: 'update',
      dryRun: true,
    });

    expect(fetchMock).toHaveBeenCalledWith(
      '/api/import?manual=true&mode=update&dryRun=true',
      expect.objectContaining({ method: 'POST' }),
    );
  });

  it('deletes by source, with the dry run in the query', async () => {
    fetchMock.mockImplementation(() => Promise.resolve(json({})));
    const api = new ApiClient({ getToken: () => 'abc' });

    await api.deleteData({ manual: true, collectors: ['osm'] }, true);
    await api.deleteData({ manual: false, collectors: ['osm', 'city'] }, false);

    expect(
      fetchMock.mock.calls.map(([path, init]) => [path, (init as RequestInit).method]),
    ).toEqual([
      ['/api/data?manual=true&collector=osm&dryRun=true', 'DELETE'],
      ['/api/data?collector=osm&collector=city', 'DELETE'],
    ]);
  });

  it('opens the collector events with the token as a subprotocol', () => {
    const sockets: { url: URL; protocols: string[] }[] = [];
    vi.stubGlobal('window', { location: { href: 'https://address.example/ui/collectors' } });
    vi.stubGlobal(
      'WebSocket',
      class {
        constructor(url: URL, protocols: string[]) {
          sockets.push({ url, protocols });
        }
      },
    );

    new ApiClient({ getToken: () => 'abc' }).openCollectorEvents();
    new ApiClient({ getToken: () => null }).openCollectorEvents();

    expect(sockets.map((s) => s.url.href)).toEqual([
      'wss://address.example/api/collector-events',
      'wss://address.example/api/collector-events',
    ]);
    expect(sockets.map((s) => s.protocols)).toEqual([
      ['address-serv.v1', 'bearer.abc'],
      ['address-serv.v1'],
    ]);
  });
});

describe('fetchUIConfig', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('reads /ui-config without a token', async () => {
    const config = {
      oidc: { issuer: 'https://idp.example', clientId: 'address', scope: 'openid' },
    };
    const fetchMock = vi.fn().mockResolvedValueOnce(json(config));
    vi.stubGlobal('fetch', fetchMock);

    await expect(fetchUIConfig()).resolves.toEqual(config);
    expect(fetchMock).toHaveBeenCalledWith('/ui-config');
  });
});

describe('a session that ended while a request was under way', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('neither retries without a token nor ends the session that followed', async () => {
    let token: string | null = 'old';
    const onSessionExpired = vi.fn();
    const fetchMock = vi.fn(async () => {
      token = null;
      return new Response('', { status: 401 });
    });
    vi.stubGlobal('fetch', fetchMock);
    const api = new ApiClient({
      getToken: () => token,
      refreshSession: async () => true,
      onSessionExpired,
    });

    await expect(api.listCities()).rejects.toBeInstanceOf(ApiError);

    expect(fetchMock).toHaveBeenCalledOnce();
    expect(onSessionExpired).not.toHaveBeenCalled();
  });
});

describe('probeCertificate', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  const answer = (res: Response) => vi.stubGlobal('fetch', vi.fn().mockResolvedValue(res));

  it('returns the account the certificate signs in', async () => {
    answer(json({ name: 'ada' }));
    await expect(probeCertificate()).resolves.toEqual({ status: 'accepted', username: 'ada' });
  });

  it('tells a certificate without an account from no certificate', async () => {
    answer(json({ error: 'unknown client certificate user' }, 401));
    await expect(probeCertificate()).resolves.toEqual({ status: 'unknown' });
    answer(json({ error: 'missing Authorization header' }, 401));
    await expect(probeCertificate()).resolves.toEqual({ status: 'none' });
  });

  it('rejects when the server cannot tell', async () => {
    answer(json({ error: 'failed to check client certificate' }, 500));
    await expect(probeCertificate()).rejects.toMatchObject({ status: 500 });
  });
});
