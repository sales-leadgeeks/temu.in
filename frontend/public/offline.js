// Shows the upcoming appointments that the app has saved for this moment. See
// src/lib/offline.ts.
const texts = {
  id: {
    title: 'Anda sedang offline',
    intro: 'Periksa koneksi internet Anda, lalu coba lagi.',
    retry: 'Coba lagi',
    heading: 'Janji temu Anda',
    saved: (when) => `Tersimpan ${when}. Perubahan setelah itu belum terlihat di sini.`,
    unpaid: 'belum dibayar'
  },
  en: {
    title: 'You are offline',
    intro: 'Check your internet connection and try again.',
    retry: 'Try again',
    heading: 'Your appointments',
    saved: (when) => `Saved ${when}. Later changes do not show here yet.`,
    unpaid: 'not paid yet'
  }
};

function line(parent, text, className) {
  if (!text) return;
  const p = document.createElement('p');
  p.textContent = text;
  if (className) p.className = className;
  parent.append(p);
}

/**
 * Opens the app again as soon as the server answers. The browser's own "online"
 * only says that there is a network, may come too early, and says nothing at all
 * when it was the server that was away.
 */
async function reopen() {
  if (document.hidden) return;
  try {
    const response = await fetch('/api/health/ready', { cache: 'no-store', signal: AbortSignal.timeout(4000) });
    if (response.ok) location.reload();
  } catch {
    // Still offline.
  }
}

async function show() {
  let language = 'id';
  try {
    if (localStorage.getItem('temu.lang') === 'en') language = 'en';
  } catch {
    // Storage is blocked.
  }
  const t = texts[language];
  document.documentElement.lang = language;
  document.title = `${t.title} - Temu.in`;
  for (const id of ['title', 'intro', 'retry', 'heading']) document.getElementById(id).textContent = t[id];
  document.getElementById('retry').addEventListener('click', () => location.reload());
  addEventListener('online', () => void reopen());
  document.addEventListener('visibilitychange', () => void reopen());
  setInterval(() => void reopen(), 5000);

  const response = 'caches' in window ? await caches.match('/offline/bookings.json') : undefined;
  if (!response) return;
  const { saved, bookings } = await response.json();
  const ahead = bookings.filter((b) => Date.parse(b.ends_at) > Date.now());
  if (ahead.length === 0) return;
  const locale = language === 'en' ? 'en-GB' : 'id-ID';
  document.getElementById('saved').textContent = t.saved(new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(saved)));
  const list = document.getElementById('list');
  for (const b of ahead) {
    const item = document.createElement('li');
    // The date is the one on the calendar of the business, whatever the zone here.
    const day = new Intl.DateTimeFormat(locale, { dateStyle: 'full', timeZone: 'UTC' }).format(new Date(`${b.booking_date}T00:00:00Z`));
    line(item, `${day}, ${b.start_time}–${b.end_time} ${b.timezone_label}`, 'when');
    line(item, `${b.service_name}, ${b.provider_name}${b.status === 'pending' ? ` (${t.unpaid})` : ''}`);
    line(item, [b.staff_name, b.address].filter(Boolean).join(' · '), 'where');
    list.append(item);
  }
  document.getElementById('bookings').hidden = false;
}

void show();
