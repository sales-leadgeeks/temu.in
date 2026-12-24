import { Navigate, Outlet, useLocation } from 'react-router';
import { PageLoading } from '@/components/ui/feedback';
import { useSession } from '@/lib/session';
import { NotFoundPage } from './status-pages';

/** Sends guests to the login page and back afterwards. */
export function RequireAccount() {
  const status = useSession((s) => s.status);
  const location = useLocation();
  if (status === 'loading') return <PageLoading />;
  // Signing out leaves this page first; React may still show it for a moment.
  if (status === 'guest' && window.location.pathname !== location.pathname) return null;
  if (status === 'guest') return <Navigate to={`/login?next=${encodeURIComponent(location.pathname + location.search)}`} replace />;
  return <Outlet />;
}

/** Other accounts see the same page as for an address that does not exist. The server checks every request itself. */
export function RequireAdmin() {
  const { status, account } = useSession();
  if (status === 'user' && account?.role !== 'admin') return <NotFoundPage />;
  return <RequireAccount />;
}
