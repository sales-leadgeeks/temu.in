import { QueryClientProvider } from '@tanstack/react-query';
import { render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createBrowserRouter, type RouteObject } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import { routes } from '@/app/routes';
import type { Schemas } from '@/api/client';
import { queryClient } from '@/lib/query';
import { signedIn } from '@/lib/session';
import { answer } from './server';

export const account: Schemas['Account'] = {
  id: 7,
  email: 'budi@example.test',
  name: 'Budi Santoso',
  role: 'user',
  locale: 'id',
  phone: '',
  is_verified: true,
  has_provider: false,
  email_reminders: true,
  email_review_requests: true, two_factor: false, has_password: true, google_linked: false, whatsapp_reminders: false
};

/** Signs in without the login form. */
export function asUser(changes: Partial<Schemas['Account']> = {}) {
  answer('get', '/notifications', { notifications: [], unread: 0, pagination: { page: 1, limit: 1, total: 0 } });
  signedIn({ token: 'access-1', user: { ...account, ...changes } });
}

// Pages load on demand. Loading them all before the first test keeps the time
// that takes out of the assertions that wait for a page.
async function preload(list: RouteObject[]): Promise<void> {
  for (const route of list) {
    if (typeof route.lazy === 'function') await route.lazy();
    if (route.children) await preload(route.children);
  }
}
beforeAll(() => preload(routes), 60_000);

/** Renders the whole app at an address. */
export function open(path: string) {
  window.history.replaceState(null, '', path);
  const router = createBrowserRouter(routes);
  const user = userEvent.setup();
  render(
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  );
  return { user, path: () => window.location.pathname + window.location.search };
}
