/** Where to go after signing in. Only addresses inside the app are accepted. */
export function safeNext(params: URLSearchParams, fallback = '/'): string {
  const next = params.get('next');
  return next && /^\/(?![/\\])/.test(next) ? next : fallback;
}

export function withNext(path: string, params: URLSearchParams): string {
  const next = params.get('next');
  return next ? `${path}?next=${encodeURIComponent(next)}` : path;
}
