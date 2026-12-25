import { useEffect, useEffectEvent, useState } from 'react';

/** Seconds until an instant, also as "12:05". Calls onEnd once when it is reached. */
export function useCountdown(until: string | undefined, onEnd: () => void): { seconds: number; text: string } {
  const [now, setNow] = useState(() => Date.now());
  const ended = useEffectEvent(onEnd);
  useEffect(() => {
    if (!until) return;
    const end = new Date(until).getTime();
    const timer = setInterval(() => {
      setNow(Date.now());
      if (Date.now() < end) return;
      clearInterval(timer);
      ended();
    }, 1000);
    return () => clearInterval(timer);
  }, [until]);
  const seconds = until ? Math.max(0, Math.ceil((new Date(until).getTime() - now) / 1000)) : 0;
  return { seconds, text: `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}` };
}
