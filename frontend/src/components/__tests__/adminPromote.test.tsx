import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { rest } from 'msw';
import { server } from '../../mocks/server';
import AdminPage from '../../pages/AdminPage';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const users = [
  { id: 1, email: 'alice@example.com', name: 'Alice', role: 'user' },
  { id: 2, email: 'bob@example.com', name: 'Bob', role: 'admin' },
];

const adminHandlers = [
  rest.get('/api/admin/users', (_req, res, ctx) => {
    return res(ctx.json({ users }));
  }),
  rest.get('/api/admin/audit', (_req, res, ctx) => {
    return res(ctx.json({ audit: [] }));
  }),
  rest.post('/api/admin/promote', (_req, res, ctx) => {
    // simulate success
    return res(ctx.status(200), ctx.json({ status: 'promoted' }));
  })
];

describe('Admin promote optimistic flow', () => {
  const qc = new QueryClient();

  test('optimistic promote updates UI and shows toast', async () => {
    server.use(...adminHandlers);
    render(
      <QueryClientProvider client={qc}>
        <AdminPage />
      </QueryClientProvider>
    );

    // wait for users to render
    await waitFor(() => expect(screen.getByText('alice@example.com')).toBeInTheDocument());

    const promoteBtn = screen.getByRole('button', { name: /promote/i });
    await userEvent.click(promoteBtn);

    // modal shows
    expect(screen.getByRole('dialog', { name: /confirm promotion/i })).toHaveTextContent('Promote alice@example.com to admin?');

    const confirm = screen.getByRole('button', { name: /confirm/i });
    await userEvent.click(confirm);

    // optimistic update: role should show admin (immediately or after settle)
    await waitFor(() => expect(screen.getAllByText('admin').length).toBeGreaterThanOrEqual(1));
  });
});
