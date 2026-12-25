import { useEffect } from 'react';
import { api } from '@/api/client';
import { saveForOffline } from '@/lib/offline';
import { useSession } from '@/lib/session';

/** Keeps the copy of the next appointments for the offline page up to date. */
export function OfflineCopy() {
  const status = useSession((s) => s.status);
  const { data } = api.useQuery('get', '/api/bookings', { params: { query: { scope: 'upcoming', limit: 20 } } }, { enabled: status === 'user', staleTime: 300_000 });
  useEffect(() => {
    if (status === 'user' && data) void saveForOffline(data.bookings);
  }, [status, data]);
  return null;
}
