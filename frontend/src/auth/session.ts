import type { User } from 'oidc-client-ts';
import type { CertificateProbe } from '../api/ApiClient';
import { displayName, isUsable } from '../api/oidc';

/** How the user is signed in: at the OpenID provider, or by the client
 * certificate that the browser presents to the reverse proxy by itself. */
export type SignInMethod = 'oidc' | 'certificate';

export interface Session {
  method: SignInMethod;
  /** A display name. */
  username: string;
}

/** Whether a stored user is still a session. An expired token is one if it can
 * be renewed: the first request gets a 401 and renews it. */
export function hasOidcSession(user: User | null | undefined): user is User {
  return !!user && (!!user.refresh_token || isUsable(user));
}

/** The session, if any. Like on the server, a token wins over a certificate. */
export function currentSession(
  user: User | null | undefined,
  certificateUser: string | null | undefined,
): Session | null {
  if (hasOidcSession(user)) return { method: 'oidc', username: displayName(user) };
  if (certificateUser) return { method: 'certificate', username: certificateUser };
  return null;
}

/** What the login page says after `probe` found no usable certificate, or
 * `fallback` if there simply is none. */
export function certificateMessage(
  probe: CertificateProbe,
  fallback: string | null = null,
): string | null {
  switch (probe.status) {
    case 'accepted':
      return null;
    case 'unknown':
      return 'Your client certificate matches no account on this server. Sign in with SSO instead: the first sign-in creates your account.';
    case 'none':
      return fallback;
  }
}
