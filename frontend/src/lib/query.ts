import { QueryClient } from '@tanstack/react-query';
import { ApiError } from '@/api/errors';

/** Only failures that may pass by themselves are worth another try. */
function retry(failures: number, error: unknown) {
  return failures < 2 && error instanceof ApiError && (error.status === 0 || error.status >= 500);
}

export const queryClient = new QueryClient({
  defaultOptions: { queries: { retry, staleTime: 15_000 }, mutations: { retry: false } }
});

/** Marks everything loaded from paths with this prefix as outdated. */
export function refreshPaths(...prefixes: string[]) {
  return queryClient.invalidateQueries({ predicate: (q) => prefixes.some((p) => String(q.queryKey[1]).startsWith(p)) });
}
