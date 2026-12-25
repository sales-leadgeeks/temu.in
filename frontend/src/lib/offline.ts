import type { Schemas } from '@/api/client';

// The offline page (public/offline.js) reads what is saved here. It is a plain
// copy of the next appointments, and gone as soon as the account signs out.
const store = 'temu-bookings';
const address = '/offline/bookings.json';

// One step at a time: a copy that is still being written when somebody signs out
// must not appear after it was deleted.
let last: Promise<unknown> = Promise.resolve();

function inOrder(step: () => Promise<unknown>) {
  if (!('caches' in window)) return last;
  last = last.then(step).catch(() => {
    // Storage is full or blocked: the offline page shows no appointments.
  });
  return last;
}

export function saveForOffline(bookings: Schemas['CustomerBooking'][]) {
  const body = {
    saved: new Date().toISOString(),
    bookings: bookings
      .filter((b) => !b.is_offer)
      .map(({ booking_date, start_time, end_time, ends_at, timezone_label, service_name, provider_name, staff_name, address: where, status }) => ({
        booking_date,
        start_time,
        end_time,
        ends_at,
        timezone_label,
        service_name,
        provider_name,
        staff_name,
        address: where,
        status
      }))
  };
  return inOrder(async () => {
    const cache = await caches.open(store);
    await cache.put(address, new Response(JSON.stringify(body), { headers: { 'Content-Type': 'application/json' } }));
  });
}

export const forgetOffline = () => inOrder(() => caches.delete(store));

/** The service worker shows the offline page. Development does without it. */
export function registerOffline() {
  if (!import.meta.env.PROD || !('serviceWorker' in navigator)) return;
  window.addEventListener('load', () => {
    navigator.serviceWorker.register('/sw.js').catch(() => {
      // Private windows may refuse it. The app works without.
    });
  });
}
