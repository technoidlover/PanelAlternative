import type { BrowserSession, HealthResponse } from './types';
import { ApiError } from './client';

let pendingFragmentToken: string | null = null;
let fragmentInspected = false;

/**
 * Extracts `#login_token=...` once from the URL fragment into memory and immediately
 * strips the fragment via `history.replaceState` before any API request executes.
 */
export function takeBootFragmentToken(): string | null {
  if (!fragmentInspected) {
    fragmentInspected = true;
    if (typeof window !== 'undefined') {
      const rawHash = window.location.hash;
      if (rawHash && rawHash.length > 1) {
        const params = new URLSearchParams(rawHash.slice(1));
        const token = params.get('login_token');
        if (token) {
          pendingFragmentToken = token;
        }
        window.history.replaceState(
          null,
          '',
          window.location.pathname + window.location.search,
        );
      }
    }
  }
  const token = pendingFragmentToken;
  pendingFragmentToken = null;
  return token;
}

export interface BootResolution {
  health: HealthResponse | null;
  healthError: string | null;
  session: BrowserSession | null;
  bootExchangeError: string | null;
}

export interface BootDeps {
  bootToken: string | null;
  getHealth: () => Promise<HealthResponse>;
  exchangeToken: (token: string) => Promise<BrowserSession>;
  getSession: () => Promise<BrowserSession>;
}

/**
 * Creates a once-only boot resolver so React StrictMode double-mounting shares
 * the same single-use token exchange Promise instead of consuming the token twice.
 */
export function createOnceBootResolver(deps: BootDeps): () => Promise<BootResolution> {
  let sharedPromise: Promise<BootResolution> | null = null;

  return () => {
    if (sharedPromise) {
      return sharedPromise;
    }

    sharedPromise = (async (): Promise<BootResolution> => {
      let health: HealthResponse | null = null;
      let healthError: string | null = null;
      try {
        health = await deps.getHealth();
      } catch (err) {
        if (err instanceof ApiError) {
          healthError = `${err.message} (${err.code})`;
        } else {
          healthError = 'Không kết nối được tới API /healthz.';
        }
      }

      let bootExchangeError: string | null = null;
      if (deps.bootToken) {
        try {
          const session = await deps.exchangeToken(deps.bootToken);
          return { health, healthError, session, bootExchangeError: null };
        } catch (err) {
          if (err instanceof ApiError) {
            bootExchangeError = `${err.message} (${err.code}${err.requestId ? `, ${err.requestId}` : ''})`;
          } else {
            bootExchangeError = 'Không thể xác thực liên kết đăng nhập.';
          }
        }
      }

      try {
        const session = await deps.getSession();
        return { health, healthError, session, bootExchangeError };
      } catch {
        return { health, healthError, session: null, bootExchangeError };
      }
    })();

    return sharedPromise;
  };
}
