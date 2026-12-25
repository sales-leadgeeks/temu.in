import { ApiError } from '@/api/errors';

/** The version of the app; set by the build. */
export const release = (import.meta.env.VITE_RELEASE as string | undefined) ?? 'dev';

const maxReports = 5;
const sent = new Set<string>();

/**
 * Tells the server about an error in the app. The server removes what looks
 * personal and passes it on to Sentry when that is configured. Answers of the
 * API are not errors of the app, and one page does not report the same twice.
 */
export function report(error: unknown) {
  if (!import.meta.env.PROD || error instanceof ApiError) return;
  if (error instanceof DOMException && error.name === 'AbortError') return;
  const message = error instanceof Error ? `${error.name}: ${error.message}` : String(error);
  if (sent.has(message) || sent.size >= maxReports) return;
  sent.add(message);
  const body = JSON.stringify({ message: message.slice(0, 2000), stack: error instanceof Error ? error.stack?.slice(0, 8000) : undefined, page: window.location.pathname.slice(0, 300), release });
  fetch('/api/client-errors', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body, keepalive: true }).catch(() => {
    // Offline, or blocked. Nothing more to do.
  });
}

export function watchErrors() {
  window.addEventListener('error', (e) => {
    if (e.error) report(e.error);
  });
  window.addEventListener('unhandledrejection', (e) => report(e.reason));
}
