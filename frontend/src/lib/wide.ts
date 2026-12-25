import { useSyncExternalStore } from 'react';

const query = () => window.matchMedia?.('(min-width: 1024px)');

/** Whether there is room for a second column, for what is not even loaded without it. */
export function useWide(): boolean {
  return useSyncExternalStore(
    (notify) => {
      const media = query();
      media?.addEventListener('change', notify);
      return () => media?.removeEventListener('change', notify);
    },
    () => query()?.matches ?? false
  );
}
