import { useEffect, useState } from 'react';
import { refreshPaths } from '@/lib/query';

/** Free times are cached under this path, whatever they are for. */
export const availabilityPath = '/api/providers/{providerId}/availability';

/**
 * Refreshes free times as soon as somebody books, cancels or changes the
 * opening hours. Returns whether that works right now; without it the caller
 * asks at intervals.
 */
export function useLiveAvailability(providerId: string, ...alsoRefresh: string[]): boolean {
  const [live, setLive] = useState(false);
  const paths = [availabilityPath, ...alsoRefresh].join(' ');
  useEffect(() => {
    if (!providerId || typeof EventSource === 'undefined') return;
    const source = new EventSource(`/api/providers/${encodeURIComponent(providerId)}/availability/stream`);
    let waiting: ReturnType<typeof setTimeout> | undefined;
    source.onopen = () => setLive(true);
    // The browser reconnects by itself, or gives up when live updates are refused.
    source.onerror = () => setLive(false);
    source.addEventListener('change', () => {
      // Everybody looking at this calendar hears it at once; they must not all
      // ask at once.
      clearTimeout(waiting);
      waiting = setTimeout(() => void refreshPaths(...paths.split(' ')), Math.random() * 700);
    });
    return () => {
      clearTimeout(waiting);
      source.close();
      setLive(false);
    };
  }, [providerId, paths]);
  return live;
}
