import { Navigate, useLocation } from 'react-router';
import Spinner from './Spinner';
import { useAppStore } from '../store/app-store';

/** Renders its children for signed-in users, optionally only for one role. */
export default function RequireAuth({ children, role }: { children: JSX.Element; role?: 'admin' }) {
  const { initialized, user } = useAppStore();
  const location = useLocation();

  if (!initialized) return <Spinner />;
  if (!user) return <Navigate to="/login" state={{ from: location }} replace />;
  if (role && user.role !== role) return <Navigate to="/" replace />;
  return children;
}
