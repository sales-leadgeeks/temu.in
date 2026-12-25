import { useEffect, useState } from 'react';
import type { Schemas } from '@/api/client';

type Slot = Schemas['TimeSlot'];

/** How long a time that has just gone stays readable, with a line through it. */
export const farewell = 1600;

/**
 * The free times of a day, together with those that were free a moment ago.
 * Somebody who was about to choose one sees why it is gone.
 */
export function useFreeTimes(slots: Slot[] | undefined, day: string | undefined): { slot: Slot; taken: boolean }[] {
  const [seen, setSeen] = useState({ slots, day });
  const [gone, setGone] = useState<Slot[]>([]);
  if (seen.slots !== slots || seen.day !== day) {
    setSeen({ slots, day });
    setGone(slots && seen.day === day ? (seen.slots ?? []).filter((s) => !slots.some((n) => n.start_time === s.start_time)) : []);
  }
  useEffect(() => {
    if (gone.length === 0) return;
    const timer = setTimeout(() => setGone([]), farewell);
    return () => clearTimeout(timer);
  }, [gone]);
  return [...(slots ?? []).map((slot) => ({ slot, taken: false })), ...gone.map((slot) => ({ slot, taken: true }))].sort((a, b) => a.slot.start_time.localeCompare(b.slot.start_time));
}
