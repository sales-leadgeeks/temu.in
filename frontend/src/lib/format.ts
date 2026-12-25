import { currentLanguage } from './i18n';

const locales = { id: 'id-ID', en: 'en-GB' } as const;
const cache = new Map<string, Intl.DateTimeFormat | Intl.NumberFormat>();

function formatter<T extends Intl.DateTimeFormat | Intl.NumberFormat>(key: string, build: (locale: string) => T): T {
  const locale = locales[currentLanguage()];
  const id = `${locale}|${key}`;
  let found = cache.get(id) as T | undefined;
  if (!found) {
    found = build(locale);
    cache.set(id, found);
  }
  return found;
}

/** "Rp150.000" in both languages, as Indonesian readers write it. */
export function rupiah(amount: number): string {
  const sign = amount < 0 ? '-' : '';
  return `${sign}Rp${new Intl.NumberFormat('id-ID').format(Math.abs(amount))}`;
}

export function count(value: number): string {
  return formatter('count', (l) => new Intl.NumberFormat(l)).format(value);
}

export function decimal(value: number): string {
  return formatter('decimal', (l) => new Intl.NumberFormat(l, { minimumFractionDigits: 1, maximumFractionDigits: 1 })).format(value);
}

/** `value` is in percent: 2.25 becomes "2,25%". */
export function percent(value: number): string {
  return formatter('percent', (l) => new Intl.NumberFormat(l, { style: 'percent', maximumFractionDigits: 2 })).format(value / 100);
}

/** Calendar dates ("2030-01-07") are the provider's wall clock and carry no zone; UTC keeps them from shifting. */
export function parseDate(date: string): Date {
  return new Date(`${date}T00:00:00Z`);
}

export function isoDate(date: Date): string {
  return date.toISOString().slice(0, 10);
}

export function addDays(date: string, days: number): string {
  const d = parseDate(date);
  d.setUTCDate(d.getUTCDate() + days);
  return isoDate(d);
}

/** Today on the wall clock of a time zone. */
export function today(timeZone = 'Asia/Jakarta', now = new Date()): string {
  return new Intl.DateTimeFormat('en-CA', { timeZone, year: 'numeric', month: '2-digit', day: '2-digit' }).format(now);
}

type DateStyle = 'full' | 'long' | 'day' | 'short' | 'weekday' | 'weekdayShort' | 'month' | 'monthYear';
const dateStyles: Record<DateStyle, Intl.DateTimeFormatOptions> = {
  full: { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' },
  long: { day: 'numeric', month: 'long', year: 'numeric' },
  short: { weekday: 'short', day: 'numeric', month: 'short' },
  day: { weekday: 'long', day: 'numeric', month: 'long' },
  weekday: { weekday: 'long' },
  weekdayShort: { weekday: 'short' },
  month: { month: 'short' },
  monthYear: { month: 'long', year: 'numeric' }
};

export function formatDate(date: string, style: DateStyle = 'long'): string {
  return formatter(`date-${style}`, (l) => new Intl.DateTimeFormat(l, { ...dateStyles[style], timeZone: 'UTC' })).format(parseDate(date));
}

/** Hours and minutes with a colon, as on every calendar here. Indonesian would write "10.00" in a sentence. */
function withClock(format: Intl.DateTimeFormat, at: Date): string {
  return format
    .formatToParts(at)
    .map((part, i, all) => (part.type === 'literal' && all[i - 1]?.type === 'hour' ? ':' : part.value))
    .join('');
}

/** An instant on the reader's own clock, for things that are not appointments, or on that of a business. */
export function formatInstant(instant: string, timeZone?: string): string {
  return withClock(formatter(`instant-${timeZone ?? ''}`, (l) => new Intl.DateTimeFormat(l, { day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit', timeZone })), new Date(instant));
}

/** An instant on the clock of a time zone, such as a cancellation deadline. */
export function formatDeadline(instant: string, timeZone: string): string {
  return withClock(formatter(`deadline-${timeZone}`, (l) => new Intl.DateTimeFormat(l, { weekday: 'long', day: 'numeric', month: 'long', hour: '2-digit', minute: '2-digit', timeZone })), new Date(instant));
}

/** "14:20", now, on the clock of a time zone. */
export function clockNow(timeZone: string, now = new Date()): string {
  return new Intl.DateTimeFormat('en-GB', { timeZone, hour: '2-digit', minute: '2-digit' }).format(now);
}
