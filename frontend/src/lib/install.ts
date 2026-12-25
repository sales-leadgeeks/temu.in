import { create } from 'zustand';

/** Chrome and Edge offer to install the app with this event; other browsers have it in their own menu. */
interface InstallEvent extends Event {
  prompt(): Promise<{ outcome: 'accepted' | 'dismissed' }>;
}

export const useInstall = create<{ event: InstallEvent | null }>(() => ({ event: null }));

export function watchInstall() {
  window.addEventListener('beforeinstallprompt', (e) => {
    e.preventDefault(); // offered in the account settings instead
    useInstall.setState({ event: e as InstallEvent });
  });
  window.addEventListener('appinstalled', () => useInstall.setState({ event: null }));
}
