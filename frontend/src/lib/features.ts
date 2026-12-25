import { api } from '@/api/client';

/** What this installation offers. It does not change while the page is open. */
export function useFeatures() {
  return api.useQuery('get', '/api/features', {}, { staleTime: Infinity }).data;
}
