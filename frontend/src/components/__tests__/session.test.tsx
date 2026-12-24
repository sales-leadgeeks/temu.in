import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes } from 'react-router';
import api, { setAccessToken } from '../../api/client';
import { mockAccount, mockRoute, signedInAs } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { useAppStore } from '../../store/app-store';
import LoginForm from '../LoginForm';
import RequireAuth from '../RequireAuth';

afterEach(() => {
  setAccessToken(null);
  act(() => useAppStore.setState({ initialized: false, user: null }));
});

describe('signing in', () => {
  it('reports a wrong password and lets the user try again', async () => {
    const user = userEvent.setup();
    const onLogin = vi.fn();
    render(<MemoryRouter><LoginForm onLogin={onLogin} /></MemoryRouter>);
    expect(screen.getByLabelText('Email')).toHaveValue('');
    expect(screen.getByLabelText('Password')).toHaveValue('');

    await user.type(screen.getByLabelText('Email'), 'demo@user.test');
    await user.type(screen.getByLabelText('Password'), 'salah');
    await user.click(screen.getByRole('button', { name: 'Login' }));
    expect(await screen.findByText('Invalid credentials')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Login' })).toBeEnabled();

    await user.clear(screen.getByLabelText('Password'));
    await user.type(screen.getByLabelText('Password'), 'password');
    await user.click(screen.getByRole('button', { name: 'Login' }));
    await waitFor(() => expect(onLogin).toHaveBeenCalled());
    expect(useAppStore.getState().user?.email).toBe('demo@user.test');
    expect(JSON.stringify({ ...localStorage })).not.toContain('mock-jwt-token');
  });
});

describe('expired access token', () => {
  /** Accepts only `fresh`, which `POST /auth/refresh` hands out. */
  function expiringApi(refreshStatus = 200) {
    let refreshes = 0;
    server.use(
      ...mockRoute('get', '/me', (req, res, ctx) =>
        req.headers.get('authorization') === 'Bearer fresh' ? res(ctx.status(200), ctx.json({ user: mockAccount() })) : res(ctx.status(401), ctx.json({ error: 'x', code: 'unauthenticated' }))),
      ...mockRoute('post', '/auth/refresh', (_req, res, ctx) => {
        refreshes += 1;
        return res(ctx.delay(20), ctx.status(refreshStatus), ctx.json(refreshStatus === 200 ? { token: 'fresh', user: mockAccount() } : { error: 'x', code: 'session_invalid' }));
      }),
    );
    return () => refreshes;
  }

  it('refreshes once for parallel requests and repeats them', async () => {
    const refreshes = expiringApi();
    setAccessToken('stale');
    const answers = await Promise.all([api.get('/me'), api.get('/me'), api.get('/me')]);
    expect(answers.map((a) => a.status)).toEqual([200, 200, 200]);
    expect(refreshes()).toBe(1);
  });

  it('signs the user out when the session has ended', async () => {
    const refreshes = expiringApi(401);
    setAccessToken('stale');
    useAppStore.setState({ initialized: true, user: mockAccount() });
    await expect(api.get('/me')).rejects.toMatchObject({ response: { status: 401 } });
    expect(refreshes()).toBe(1);
    expect(useAppStore.getState().user).toBeNull();
  });

  it('keeps the user signed in when the refresh fails for another reason', async () => {
    expiringApi(503);
    setAccessToken('stale');
    useAppStore.setState({ initialized: true, user: mockAccount() });
    await expect(api.get('/me')).rejects.toMatchObject({ response: { status: 401 } });
    expect(useAppStore.getState().user).not.toBeNull();
  });

  it('does not refresh for anonymous visitors', async () => {
    const refreshes = expiringApi();
    await expect(api.get('/me')).rejects.toMatchObject({ response: { status: 401 } });
    expect(refreshes()).toBe(0);
  });
});

describe('protected routes', () => {
  function renderAt(path: string) {
    render(
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/" element={<p>home</p>} />
          <Route path="/login" element={<p>login page</p>} />
          <Route path="/bookings" element={<RequireAuth><p>my bookings</p></RequireAuth>} />
          <Route path="/admin" element={<RequireAuth role="admin"><p>admin area</p></RequireAuth>} />
        </Routes>
      </MemoryRouter>,
    );
  }

  it('restores the session after a reload instead of asking to sign in', async () => {
    server.use(...signedInAs());
    renderAt('/bookings');
    expect(screen.queryByText('login page')).not.toBeInTheDocument();
    await act(() => useAppStore.getState().initialize());
    expect(await screen.findByText('my bookings')).toBeInTheDocument();
  });

  it('sends anonymous visitors to sign in', async () => {
    renderAt('/bookings');
    await act(() => useAppStore.getState().initialize());
    expect(await screen.findByText('login page')).toBeInTheDocument();
  });

  it('keeps customers out of the admin area', async () => {
    useAppStore.setState({ initialized: true, user: mockAccount() });
    renderAt('/admin');
    expect(await screen.findByText('home')).toBeInTheDocument();
  });

  it('lets administrators in', async () => {
    useAppStore.setState({ initialized: true, user: mockAccount({ role: 'admin' }) });
    renderAt('/admin');
    expect(await screen.findByText('admin area')).toBeInTheDocument();
  });
});
