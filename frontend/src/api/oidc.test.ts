import { afterEach, describe, expect, it, vi } from 'vitest';
import { User } from 'oidc-client-ts';
import { createUserManager, displayName, isUsable } from './oidc';

const user = (profile: Record<string, string>, accessToken = 'at', expiresIn = 300) =>
  new User({
    access_token: accessToken,
    token_type: 'Bearer',
    profile: {
      sub: 'sub-1',
      iss: 'https://idp.example',
      aud: 'address',
      exp: 0,
      iat: 0,
      ...profile,
    },
    expires_at: Math.floor(Date.now() / 1000) + expiresIn,
  });

describe('displayName', () => {
  it('prefers the preferred username, then the name, the email and the subject', () => {
    expect(displayName(user({ preferred_username: 'ada', name: 'Ada', email: 'a@x' }))).toBe('ada');
    expect(displayName(user({ name: 'Ada', email: 'a@x' }))).toBe('Ada');
    expect(displayName(user({ email: 'a@x' }))).toBe('a@x');
    expect(displayName(user({}))).toBe('sub-1');
  });
});

describe('isUsable', () => {
  it('accepts a user with an unexpired access token', () => {
    expect(isUsable(user({}))).toBe(true);
  });

  it('refuses no user, an expired token and an empty one', () => {
    expect(isUsable(null)).toBe(false);
    expect(isUsable(user({}, 'at', -10))).toBe(false);
    expect(isUsable(user({}, ''))).toBe(false);
  });
});

describe('createUserManager', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('uses the code flow with the UI routes as redirect targets', () => {
    vi.stubGlobal('window', {
      location: { origin: 'https://address.example' },
      sessionStorage: new Map(),
    });

    const { settings } = createUserManager({
      oidc: { issuer: 'https://idp.example', clientId: 'address', scope: 'openid offline_access' },
      version: 'dev',
      commit: '',
    });

    expect(settings).toMatchObject({
      authority: 'https://idp.example',
      client_id: 'address',
      scope: 'openid offline_access',
      response_type: 'code',
      redirect_uri: 'https://address.example/ui/callback',
      post_logout_redirect_uri: 'https://address.example/ui/login',
      automaticSilentRenew: false,
    });
  });
});
