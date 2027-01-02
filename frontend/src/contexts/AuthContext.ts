import { createContext } from 'react';
import type { UIConfig } from '../api/types';
import type { SignInMethod } from '../auth/session';

export interface AuthState {
  /** A display name for the signed-in user, from the provider's ID token or
   * of the client certificate's user, or null with no session. */
  username: string | null;
  isAuthenticated: boolean;
  /** How the user is signed in, or null with no session. */
  method: SignInMethod | null;
  /** The current access token sent to the API, or null with no session or
   * one by client certificate, whose requests need none.
   * Stable across renders and always current, even right after a renewal. */
  getToken: () => string | null;
  /** The server's public config (OIDC client, version). */
  config: UIConfig;
  /** Set when the session ended on its own (expired and could not be
   * renewed), so the login page can say why. Cleared by `login` and
   * `logout`. */
  sessionMessage: string | null;
  /** Sends the browser to the OpenID provider; after signing in the user
   * comes back to `from` (an app path) via the callback route. With `fresh`
   * the provider asks for the credentials even if its own session is still
   * good: what the server wants to have seen recently to issue a token. */
  login: (from?: string | null, fresh?: boolean) => Promise<void>;
  /** Finishes the sign-in on the callback route; resolves the app path the
   * user started from. */
  completeLogin: () => Promise<string | null>;
  /** Ends the OIDC session on the user's request, and at the provider if it
   * supports that. The user goes on with the client certificate, if any. */
  logout: () => Promise<void>;
  /** Renews the access token with the refresh token. Concurrent calls share
   * one renewal. Resolves false if there is nothing to renew with or the
   * provider refused; rejects on a transient failure (offline), which
   * leaves the session alone. Stable across renders. */
  refreshSession: () => Promise<boolean>;
  /** Ends a session the server no longer accepts and remembers why in
   * `sessionMessage`. Does nothing if there is no session. Stable across
   * renders. */
  expireSession: () => void;
}

export const AuthContext = createContext<AuthState | null>(null);
