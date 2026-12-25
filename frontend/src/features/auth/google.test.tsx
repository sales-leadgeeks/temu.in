import { screen, waitFor } from '@testing-library/react';
import { expect, it } from 'vitest';
import { useSession } from '@/lib/session';
import { account, open } from '@/test/render';
import { answer } from '@/test/server';

it('waits for an older session to be restored before it signs in', async () => {
  answer('get', '/notifications', { notifications: [], unread: 0, pagination: { page: 1, limit: 1, total: 0 } });
  const calls = answer('post', '/auth/google/complete', { token: 't', user: account });
  useSession.setState({ status: 'loading', account: null });
  open('/login/google');
  await new Promise((resolve) => setTimeout(resolve, 50));
  expect(calls).toHaveLength(0);
  useSession.setState({ status: 'guest', account: null });
  await waitFor(() => expect(useSession.getState().status).toBe('user'));
  expect(calls).toHaveLength(1);
});

it('explains why Google was refused, without trying to sign in', async () => {
  const calls = answer('post', '/auth/google/complete', {});
  useSession.setState({ status: 'guest', account: null });
  open('/login/google?error=google_use_password');
  expect(await screen.findByText(/Email ini sudah punya akun/)).toBeInTheDocument();
  expect(calls).toHaveLength(0);
});
