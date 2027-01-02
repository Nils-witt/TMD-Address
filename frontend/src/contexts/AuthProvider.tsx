import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { ErrorResponse, type User, type UserManager } from 'oidc-client-ts';
import { Alert, Box } from '@mui/material';
import { fetchUIConfig, probeCertificate } from '../api/ApiClient.ts';
import { createUserManager, isUsable } from '../api/oidc.ts';
import type { UIConfig } from '../api/types.ts';
import { certificateMessage, currentSession, hasOidcSession } from '../auth/session.ts';
import RouteFallback from '../components/RouteFallback.tsx';
import { errorMessage } from '../lib/errors.ts';
import { ROUTES } from '../routes.ts';
import { AuthContext, type AuthState } from './AuthContext.ts';

interface LoginState {
  from?: string | null;
}

/** How a renewal ended: a new token is in place, the provider refused (the
 * session is over), or it failed for a reason that may pass (offline). */
type Renewal = 'renewed' | 'refused' | 'failed';

/** Background renewal starts this long before the access token expires. */
const RENEW_BEFORE_EXPIRY_S = 60;
/** Backoff for failed background renewals: doubles from base up to max. */
const RETRY_BASE_MS = 5_000;
const RETRY_MAX_MS = 5 * 60_000;
/** setTimeout fires immediately for delays past 2^31-1 ms. */
const MAX_TIMEOUT_MS = 2 ** 31 - 1;

/** Loads the server's OIDC config, then provides the session (see AuthState). */
export function AuthProvider({ children }: { children: ReactNode }) {
  const [setup, setSetup] = useState<{ config: UIConfig; manager: UserManager } | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    fetchUIConfig()
      .then((config) => {
        if (!cancelled) setSetup({ config, manager: createUserManager(config) });
      })
      .catch((err: unknown) => {
        if (!cancelled) setError(errorMessage(err));
      });
    return () => {
      cancelled = true;
    };
  }, []);

  if (error) {
    return (
      <Box className="route-fallback">
        <Alert severity="error">{error}</Alert>
      </Box>
    );
  }
  if (!setup) return <RouteFallback />;
  return (
    <SessionProvider config={setup.config} manager={setup.manager}>
      {children}
    </SessionProvider>
  );
}

function SessionProvider({
  config,
  manager,
  children,
}: {
  config: UIConfig;
  manager: UserManager;
  children: ReactNode;
}) {
  const queryClient = useQueryClient();
  // undefined until the stored user has been read.
  const [user, setUserState] = useState<User | null | undefined>(undefined);
  // Mirrors `user` synchronously: the API client reads the token right after
  // a renewal resolves, before React has re-rendered.
  const userRef = useRef<User | null>(null);
  const setUser = useCallback((next: User | null) => {
    userRef.current = next;
    setUserState(next);
  }, []);
  // The account the client certificate signs in, null for none, undefined
  // while the server is being asked. Only asked without an OIDC session.
  const [certificateUser, setCertificateUserState] = useState<string | null | undefined>(undefined);
  const certificateUserRef = useRef<string | null | undefined>(undefined);
  const setCertificateUser = useCallback((next: string | null | undefined) => {
    certificateUserRef.current = next;
    setCertificateUserState(next);
  }, []);
  const [sessionMessage, setSessionMessage] = useState<string | null>(null);
  const renewalInFlight = useRef<Promise<Renewal> | null>(null);

  /** Signs in with the client certificate if the server accepts it. Otherwise
   * the login page says why, or `message` if there is no certificate. */
  const tryCertificate = useCallback(
    async (message: string | null, isStale: () => boolean = () => false) => {
      let username: string | null = null;
      let shown: string | null;
      try {
        const probe = await probeCertificate();
        if (probe.status === 'accepted') username = probe.username;
        shown = certificateMessage(probe, message);
      } catch (err) {
        shown = message ?? `Could not check for a client certificate: ${errorMessage(err)}`;
      }
      if (isStale()) return;
      setSessionMessage(shown);
      setCertificateUser(username);
    },
    [setCertificateUser],
  );

  useEffect(() => {
    let cancelled = false;
    void (async () => {
      const stored = await manager.getUser().catch(() => null);
      if (cancelled) return;
      // An unusable token must not be sent: it would win over the certificate.
      setUser(hasOidcSession(stored) ? stored : null);
      // The callback page is about to complete an OIDC sign-in.
      if (hasOidcSession(stored) || window.location.pathname === ROUTES.callback) {
        setCertificateUser(null);
        return;
      }
      await tryCertificate(null, () => cancelled);
    })();
    const onLoaded = (loaded: User) => setUser(loaded);
    const onUnloaded = () => setUser(null);
    manager.events.addUserLoaded(onLoaded);
    manager.events.addUserUnloaded(onUnloaded);
    return () => {
      cancelled = true;
      manager.events.removeUserLoaded(onLoaded);
      manager.events.removeUserUnloaded(onUnloaded);
    };
  }, [manager, setUser, setCertificateUser, tryCertificate]);

  const endSession = useCallback(async () => {
    await manager.removeUser();
    setUser(null);
    // Cached API data belongs to the user who fetched it: without this the
    // next sign-in would briefly see the previous user's data.
    queryClient.clear();
  }, [manager, queryClient, setUser]);

  const getToken = useCallback(() => userRef.current?.access_token ?? null, []);

  const renew = useCallback((): Promise<Renewal> => {
    renewalInFlight.current ??= (async (): Promise<Renewal> => {
      const current = await manager.getUser();
      if (!current?.refresh_token) return 'refused';
      try {
        // With a refresh token this is a plain token request, no iframe.
        const renewed = await manager.signinSilent();
        return isUsable(renewed) ? 'renewed' : 'refused';
      } catch (err) {
        // An error answer from the provider (e.g. invalid_grant) means the
        // refresh token is no good; anything else (offline, timeout) may pass.
        return err instanceof ErrorResponse ? 'refused' : 'failed';
      }
    })().finally(() => {
      renewalInFlight.current = null;
    });
    return renewalInFlight.current;
  }, [manager]);

  const refreshSession = useCallback(async () => {
    const result = await renew();
    if (result === 'failed') throw new Error('could not reach the identity provider');
    return result === 'renewed';
  }, [renew]);

  const expireSession = useCallback(() => {
    // Late failures of requests from a session that already ended (logout,
    // or a previous expiry) must not announce an expiry that didn't happen.
    if (userRef.current) {
      // Cleared at once, so that further failures don't end the session again.
      setUser(null);
      setCertificateUser(undefined);
      void endSession().finally(() =>
        tryCertificate('Your session has expired. Please sign in again.'),
      );
      return;
    }
    if (certificateUserRef.current) {
      setCertificateUser(null);
      queryClient.clear();
      setSessionMessage('The server no longer accepts your client certificate.');
    }
  }, [endSession, queryClient, setUser, setCertificateUser, tryCertificate]);

  // Background refresh: renew shortly before the access token expires, so
  // requests rarely hit a 401 and an idle tab keeps its session. Failed
  // attempts are retried with backoff until the provider refuses. Timers
  // stall while the device sleeps, so waking up or coming back online
  // re-checks right away. A renewal loads a new user, which reschedules.
  useEffect(() => {
    const expiresAt = user?.expires_at;
    if (!user?.refresh_token || expiresAt === undefined) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let failures = 0;
    let stopped = false;

    const untilDue = () => Math.max(0, (expiresAt - RENEW_BEFORE_EXPIRY_S) * 1000 - Date.now());
    const schedule = (ms: number) => {
      clearTimeout(timer);
      timer = setTimeout(() => void run(), Math.min(ms, MAX_TIMEOUT_MS));
    };
    const run = async () => {
      if (untilDue() > 0 && failures === 0) {
        // A clamped or early wake-up: not due yet.
        schedule(untilDue());
        return;
      }
      const result = await renew();
      if (stopped || result === 'renewed') return;
      if (result === 'refused') {
        expireSession();
        return;
      }
      failures++;
      schedule(Math.min(RETRY_BASE_MS * 2 ** (failures - 1), RETRY_MAX_MS));
    };
    const onWake = () => {
      if (document.visibilityState !== 'visible') return;
      if (failures > 0 || untilDue() === 0) schedule(0);
    };

    schedule(untilDue());
    document.addEventListener('visibilitychange', onWake);
    window.addEventListener('online', onWake);
    return () => {
      stopped = true;
      clearTimeout(timer);
      document.removeEventListener('visibilitychange', onWake);
      window.removeEventListener('online', onWake);
    };
  }, [user, renew, expireSession]);

  const login = useCallback(
    async (from?: string | null, fresh = false) => {
      setSessionMessage(null);
      await manager.signinRedirect({
        state: { from: from ?? null } satisfies LoginState,
        ...(fresh ? { prompt: 'login' } : {}),
      });
    },
    [manager],
  );

  const completeLogin = useCallback(async () => {
    let signedIn: User;
    try {
      signedIn = await manager.signinRedirectCallback();
    } catch (err) {
      // Cancelled or failed: a certificate still signs the user in.
      await tryCertificate(null);
      throw err;
    }
    setSessionMessage(null);
    setUser(signedIn);
    return (signedIn.state as LoginState | undefined)?.from ?? null;
  }, [manager, setUser, tryCertificate]);

  const logout = useCallback(async () => {
    const current = await manager.getUser();
    await endSession();
    setSessionMessage(null);
    let endSessionEndpoint: string | undefined;
    try {
      endSessionEndpoint = await manager.metadataService.getEndSessionEndpoint();
    } catch {
      endSessionEndpoint = undefined;
    }
    // Without an end-session endpoint the provider session stays; signing
    // out here still forgets this tab's tokens.
    if (endSessionEndpoint) {
      await manager.signoutRedirect({ id_token_hint: current?.id_token });
    } else {
      await tryCertificate(null);
    }
  }, [manager, endSession, tryCertificate]);

  const session = currentSession(user, certificateUser);
  const username = session?.username ?? null;
  const method = session?.method ?? null;
  const value = useMemo<AuthState>(
    () => ({
      username,
      isAuthenticated: method !== null,
      method,
      getToken,
      config,
      sessionMessage,
      login,
      completeLogin,
      logout,
      refreshSession,
      expireSession,
    }),
    [
      username,
      method,
      getToken,
      config,
      sessionMessage,
      login,
      completeLogin,
      logout,
      refreshSession,
      expireSession,
    ],
  );

  if (user === undefined || certificateUser === undefined) return <RouteFallback />;
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}
