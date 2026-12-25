import { useQuery } from '@tanstack/react-query';
import { api } from '@/api/client';

/** What this installation offers. It does not change while the page is open. */
export const features = api.queryOptions('get', '/api/features', {}, { staleTime: Infinity });

export function useFeatures() {
  return useQuery(features).data;
}
