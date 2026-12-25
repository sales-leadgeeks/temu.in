import { create } from 'zustand';
import { http, refreshSession, setAccessToken, setSessionEndedHandler, type Schemas } from '@/api/client';
import { ApiError } from '@/api/errors';
import { forgetOffline } from '@/lib/offline';
import { queryClient } from '@/lib/query';

type Account = Schemas['Account'];

interface SessionState {
  /** "loading" only while a returning visitor's session is being restored. */
  status: 'loading' | 'guest' | 'user';
  account: Account | null;
}

const hintKey = 'temu.returning';

/** Remembers that this browser was signed in, so first-time visitors do not trigger a pointless request. */
const hint = {
  get: () => {
    try {
      return localStorage.getItem(hintKey) === '1';
    } catch {
      return true;
    }
  },
  set: (on: boolean) => {
    try {
      if (on) localStorage.setItem(hintKey, '1');
      else localStorage.removeItem(hintKey);
    } catch {
      // Storage is blocked: the session is looked up on every visit.
    }
  }
};

export const useSession = create<SessionState>(() => ({ status: hint.get() ? 'loading' : 'guest', account: null }));

export function signedIn(auth: Schemas['AuthResponse']) {
  setAccessToken(auth.token);
  hint.set(true);
  useSession.setState({ status: 'user', account: auth.user });
}

export function setAccount(account: Account) {
  useSession.setState({ account });
}

/** Loads the account again, for example after the email was verified in another tab. */
export async function reloadAccount() {
  const { data } = await http.GET('/api/me');
  if (data) setAccount(data.user);
}

/** Forgets the account and everything loaded for it. */
export function endSession() {
  setAccessToken(null);
  hint.set(false);
  queryClient.clear();
  void forgetOffline();
  useSession.setState({ status: 'guest', account: null });
}

export async function restoreSession() {
  if (useSession.getState().status !== 'loading') return;
  try {
    signedIn(await refreshSession());
  } catch (error) {
    if (error instanceof ApiError && error.status === 401) {
      hint.set(false);
      void forgetOffline();
    }
    useSession.setState({ status: 'guest', account: null });
  }
}

export async function signOut() {
  hint.set(false);
  try {
    await http.POST('/api/auth/logout');
  } finally {
    endSession();
  }
}

setSessionEndedHandler(endSession);
