import { describe, expect, it } from 'vitest';
import { User } from 'oidc-client-ts';
import { certificateMessage, currentSession } from './session';

const user = (expiresIn: number, refreshToken?: string) =>
  new User({
    access_token: 'at',
    token_type: 'Bearer',
    refresh_token: refreshToken,
    profile: {
      sub: 'sub-1',
      iss: 'https://idp.example',
      aud: 'address',
      exp: 0,
      iat: 0,
      preferred_username: 'ada',
    },
    expires_at: Math.floor(Date.now() / 1000) + expiresIn,
  });

describe('currentSession', () => {
  it('prefers the OIDC session to the certificate', () => {
    expect(currentSession(user(300), 'grace')).toEqual({ method: 'oidc', username: 'ada' });
  });

  it('keeps an expired OIDC session that can be renewed', () => {
    expect(currentSession(user(-10, 'rt'), 'grace')?.method).toBe('oidc');
  });

  it('uses the certificate without a usable OIDC session', () => {
    const certificate = { method: 'certificate', username: 'grace' };
    expect(currentSession(null, 'grace')).toEqual(certificate);
    expect(currentSession(user(-10), 'grace')).toEqual(certificate);
  });

  it('is null with neither', () => {
    expect(currentSession(null, null)).toBeNull();
    expect(currentSession(undefined, undefined)).toBeNull();
  });
});

describe('certificateMessage', () => {
  it('explains a certificate without an account, else keeps the fallback', () => {
    expect(certificateMessage({ status: 'unknown' }, 'expired')).toContain('matches no account');
    expect(certificateMessage({ status: 'none' }, 'expired')).toBe('expired');
    expect(certificateMessage({ status: 'none' })).toBeNull();
    expect(certificateMessage({ status: 'accepted', username: 'a' }, 'expired')).toBeNull();
  });
});
