import { create } from 'zustand';
import { logout as apiLogout } from '../api';
import { refreshSession, setAccessToken, setSessionEndedHandler, type Account } from '../api/client';

interface AppState {
  /** False until the first attempt to restore the session has finished. */
  initialized: boolean;
  user: Account | null;
  initialize: () => Promise<void>;
  setUser: (user: Account | null) => void;
  logout: () => Promise<void>;
}

export const useAppStore = create<AppState>((set) => ({
  initialized: false,
  user: null,
  setUser: (user) => set({ user }),
  initialize: async () => {
    try {
      const { user } = await refreshSession();
      set({ user, initialized: true });
    } catch {
      set({ user: null, initialized: true });
    }
  },
  logout: async () => {
    try {
      await apiLogout();
    } finally {
      setAccessToken(null);
      set({ user: null });
    }
  },
}));

setSessionEndedHandler(() => useAppStore.setState({ user: null }));
