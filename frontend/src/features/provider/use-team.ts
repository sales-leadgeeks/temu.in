import { api, type Schemas } from '@/api/client';
import { useProvider } from './shared';

export type Person = Schemas['Staff'];

/** The people of the business. `several` says whether choosing one makes sense. */
export function useTeam() {
  const provider = useProvider();
  const query = api.useQuery('get', '/api/providers/{providerId}/staff', { params: { path: { providerId: provider.id }, query: { limit: 100 } } });
  const people = query.data?.staff ?? [];
  return {
    people,
    several: people.length > 1,
    /** A business of one person appears under its own name. */
    nameOf: (person: Pick<Person, 'name'>) => person.name || provider.business_name,
    isPending: query.isPending,
    error: query.error,
    refetch: () => void query.refetch()
  };
}
