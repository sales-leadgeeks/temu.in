import { api, type Schemas } from '@/api/client';
import { useSession } from '@/lib/session';

/** The business the signed-in user owns, if there is one. */
export function useMyProvider(): { provider?: Schemas['ProviderProfile']; isLoading: boolean; error: unknown; refetch: () => void } {
  const enabled = useSession((s) => s.account?.has_provider ?? false);
  const { data, error, isLoading, refetch } = api.useQuery('get', '/api/providers/me', {}, { enabled, staleTime: 60_000 });
  return { provider: enabled ? data?.provider : undefined, isLoading, error, refetch: () => void refetch() };
}
