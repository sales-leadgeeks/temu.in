import axios, { type AxiosError, type InternalAxiosRequestConfig } from 'axios';
import type { components } from './schema';

type AuthResponse = components['schemas']['AuthResponse'];
export type Account = components['schemas']['Account'];

/**
 * The access token lives only in this module: never in localStorage, where any
 * injected script could read it. A reload gets a new one through the HttpOnly
 * session cookie.
 */
let accessToken: string | null = null;
let onSessionEnded: () => void = () => undefined;

export function setAccessToken(token: string | null) {
  accessToken = token;
}

/** Called when the server says the session is over. */
export function setSessionEndedHandler(handler: () => void) {
  onSessionEnded = handler;
}

const api = axios.create({ baseURL: import.meta.env.VITE_API_URL ?? '/api', withCredentials: true });

api.interceptors.request.use((config) => {
  if (accessToken) config.headers.set('Authorization', `Bearer ${accessToken}`);
  return config;
});

let refreshing: Promise<AuthResponse> | null = null;

/** Exchanges the session cookie for an access token. Parallel callers share one request. */
export function refreshSession(): Promise<AuthResponse> {
  refreshing ??= api
    .post<AuthResponse>('/auth/refresh')
    .then((res) => {
      setAccessToken(res.data.token);
      return res.data;
    })
    .finally(() => {
      refreshing = null;
    });
  return refreshing;
}

type Retriable = InternalAxiosRequestConfig & { retried?: boolean };

api.interceptors.response.use(undefined, async (error: AxiosError) => {
  const config = error.config as Retriable | undefined;
  // An auth endpoint's 401 is its answer (wrong password, ended session), not
  // an expired token. Refreshing for it would wait for itself.
  const canRefresh = error.response?.status === 401 && config && !config.retried && !config.url?.startsWith('/auth/') && accessToken !== null;
  if (!canRefresh) return Promise.reject(error);
  config.retried = true;
  try {
    await refreshSession();
  } catch (refreshError) {
    if (axios.isAxiosError(refreshError) && refreshError.response?.status === 401) {
      setAccessToken(null);
      onSessionEnded();
    }
    return Promise.reject(error);
  }
  return api(config);
});

export default api;
