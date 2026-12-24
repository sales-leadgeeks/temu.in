import { screen, waitFor } from '@testing-library/react';
import { HttpResponse } from 'msw';
import { http, refreshSession, setAccessToken } from '@/api/client';
import { ApiError } from '@/api/errors';
import { restoreSession, signOut, useSession } from '@/lib/session';
import { account, asUser, open } from '@/test/render';
import { answer, failure } from '@/test/server';

const auth = (token: string) => ({ token, user: account });

describe('signing in', () => {
  it('shows why a sign-in was refused, and lets the visitor try again', async () => {
    let attempts = 0;
    answer('post', '/auth/login', () => (++attempts === 1 ? failure('bad_credentials', 401) : auth('t')));
    answer('get', '/notifications', { notifications: [], unread: 0, pagination: { page: 1, limit: 1, total: 0 } });
    answer('get', '/bookings', { bookings: [], pagination: { page: 1, limit: 10, total: 0 } });
    // A refresh here would mean the 401 of the login form was taken for an expired session.
    const refreshes = answer('post', '/auth/refresh', auth('x'));
    const { user, path } = open('/login?next=/bookings');
    await user.type(await screen.findByLabelText('Email'), 'budi@example.test');
    await user.type(screen.getByLabelText('Kata sandi'), 'salah');
    await user.click(screen.getByRole('main').querySelector('button[type=submit]')!);
    expect(await screen.findByRole('alert')).toHaveTextContent('Email atau kata sandi salah.');
    await user.click(screen.getByRole('main').querySelector('button[type=submit]')!);
    await waitFor(() => expect(path()).toBe('/bookings'));
    expect(refreshes).toHaveLength(0);
  });

  it.each(['//evil.example', 'https://evil.example', '/\\evil.example', 'javascript:alert(1)'])('does not follow %s after signing in', async (next) => {
    asUser();
    answer('get', '/categories', { categories: [] });
    answer('get', '/cities', { cities: [] });
    answer('get', '/providers', { providers: [], pagination: { page: 1, limit: 6, total: 0 } });
    const { path } = open(`/login?next=${encodeURIComponent(next)}`);
    await waitFor(() => expect(path()).toBe('/'));
  });

  it('sends guests to the login page and remembers where they wanted to go', async () => {
    useSession.setState({ status: 'guest', account: null });
    const { path } = open('/bookings/5?x=1');
    await waitFor(() => expect(path()).toBe('/login?next=%2Fbookings%2F5%3Fx%3D1'));
  });

  it('hides the administration from everybody else', async () => {
    asUser();
    open('/admin/users');
    expect(await screen.findByRole('heading', { name: 'Halaman ini tidak ada' })).toBeInTheDocument();
  });
});

describe('the session', () => {
  it('renews an expired token once for parallel requests and repeats them with their body', async () => {
    setAccessToken('old');
    const refreshes = answer('post', '/auth/refresh', auth('new'));
    const tokens: (string | null)[] = [];
    const calls = answer('put', '/me', ({ headers }) => {
      tokens.push(headers.get('Authorization'));
      return headers.get('Authorization') === 'Bearer new' ? { user: account } : failure('unauthenticated', 401);
    });
    const body = { name: 'Budi', phone: '', locale: 'id' as const, email_reminders: true, email_review_requests: true };
    const results = await Promise.all([http.PUT('/api/me', { body }), http.PUT('/api/me', { body })]);
    expect(results.map((r) => r.data?.user.name)).toEqual(['Budi Santoso', 'Budi Santoso']);
    expect(refreshes).toHaveLength(1);
    expect(tokens.filter((t) => t === 'Bearer new')).toHaveLength(2);
    expect(calls.at(-1)?.body).toEqual(body);
  });

  it('ends when the server says so, and forgets everything', async () => {
    asUser();
    answer('get', '/bookings', () => failure('session_invalid', 401));
    answer('post', '/auth/refresh', () => failure('session_invalid', 401));
    const { path } = open('/bookings');
    await waitFor(() => expect(path()).toBe('/login?next=%2Fbookings'));
    expect(useSession.getState()).toMatchObject({ status: 'guest', account: null });
    expect(localStorage.getItem('temu.returning')).toBeNull();
  });

  it('survives a refresh that fails for another reason', async () => {
    asUser();
    answer('post', '/auth/refresh', () => failure('internal', 503));
    answer('get', '/me', () => failure('unauthenticated', 401));
    await expect(http.GET('/api/me')).rejects.toMatchObject({ status: 503 });
    expect(useSession.getState().status).toBe('user');
  });

  it('asks the server only when this browser was signed in before', async () => {
    const refreshes = answer('post', '/auth/refresh', auth('t'));
    useSession.setState({ status: 'guest', account: null });
    await restoreSession();
    expect(refreshes).toHaveLength(0);
    useSession.setState({ status: 'loading' });
    await restoreSession();
    expect(useSession.getState()).toMatchObject({ status: 'user', account });
  });

  it('is over even when signing out cannot reach the server', async () => {
    asUser();
    answer('post', '/auth/logout', () => HttpResponse.error());
    await expect(signOut()).rejects.toBeInstanceOf(ApiError);
    expect(useSession.getState().status).toBe('guest');
  });

  it('never keeps the access token where a script could read it', async () => {
    answer('post', '/auth/refresh', auth('secret-token'));
    await refreshSession();
    expect(JSON.stringify({ ...localStorage, ...sessionStorage })).not.toContain('secret-token');
  });
});
