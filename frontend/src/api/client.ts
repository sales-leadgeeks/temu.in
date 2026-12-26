import createFetchClient from 'openapi-fetch';
import createQueryClient from 'openapi-react-query';
import { ApiError, toApiError } from './errors';
import type { components, paths } from './schema';
import { saveBlob } from '@/lib/download';

export type Schemas = components['schemas'];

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

async function send(request: Request): Promise<Response> {
  try {
    return await fetch(request);
  } catch (error) {
    if (request.signal.aborted) throw error;
    throw new ApiError(0, 'network');
  }
}

let refreshing: Promise<Schemas['AuthResponse']> | null = null;

/** Exchanges the session cookie for an access token. Parallel callers share one request. */
export function refreshSession(): Promise<Schemas['AuthResponse']> {
  refreshing ??= send(new Request(new URL('/api/auth/refresh', window.location.origin), { method: 'POST', credentials: 'same-origin' }))
    .then(async (response) => {
      if (!response.ok) throw await toApiError(response);
      const body = (await response.json()) as Schemas['AuthResponse'];
      setAccessToken(body.token);
      return body;
    })
    .finally(() => {
      refreshing = null;
    });
  return refreshing;
}

/** fetch with the access token. It renews an expired one once, and turns every failure into an ApiError. */
async function authorizedFetch(request: Request): Promise<Response> {
  // An auth endpoint's 401 is its answer (wrong password, ended session), not
  // an expired token. Refreshing for it would wait for itself.
  const renewable = accessToken !== null && !new URL(request.url).pathname.startsWith('/api/auth/');
  const retry = renewable ? request.clone() : null;
  const used = accessToken;
  if (used) request.headers.set('Authorization', `Bearer ${used}`);
  let response = await send(request);
  if (response.status === 401 && retry) {
    try {
      // Another request may have renewed the token while this one was under way.
      if (accessToken === used || accessToken === null) await refreshSession();
    } catch (error) {
      if (error instanceof ApiError && error.status === 401) {
        setAccessToken(null);
        onSessionEnded();
      }
      throw error;
    }
    retry.headers.set('Authorization', `Bearer ${accessToken}`);
    response = await send(retry);
  }
  if (!response.ok) throw await toApiError(response);
  return response;
}

/** Typed by the OpenAPI document. Failures are thrown as ApiError. */
export const http = createFetchClient<paths>({ baseUrl: window.location.origin, credentials: 'same-origin', fetch: authorizedFetch });

/** TanStack Query on top of `http`; keys are [method, path, params]. */
export const api = createQueryClient(http);

/** Uploads one photo; openapi-fetch does not build multipart bodies. */
export async function uploadPhoto(providerId: string, file: Blob): Promise<Schemas['Photo']> {
  const form = new FormData();
  form.append('photo', file, 'photo');
  const response = await authorizedFetch(new Request(new URL(`/api/providers/${providerId}/photos`, window.location.origin), { method: 'POST', body: form, credentials: 'same-origin' }));
  return ((await response.json()) as { photo: Schemas['Photo'] }).photo;
}

/** Fetches a protected file and hands it to the browser as a download. */
export async function download(path: string, name: string): Promise<void> {
  const response = await authorizedFetch(new Request(new URL(path, window.location.origin), { credentials: 'same-origin' }));
  saveBlob(/filename="([^"]+)"/.exec(response.headers.get('Content-Disposition') ?? '')?.[1] ?? name, await response.blob());
}
