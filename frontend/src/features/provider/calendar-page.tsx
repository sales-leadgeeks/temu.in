import { useQueries, useQuery } from '@tanstack/react-query';
import { ChevronLeft, ChevronRight } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useSearchParams } from 'react-router';
import { api, http, type Schemas } from '@/api/client';
import { Button } from '@/components/ui/button';
import { Loading, LoadError } from '@/components/ui/feedback';
import { choice, ChoiceRow, Select } from '@/components/ui/form';
import { PageHeader } from '@/components/ui/layout';
import { Mark, type MarkKind } from '@/components/ui/mark';
import { cn } from '@/lib/cn';
import { addDays, clockNow, formatDate, isoDate, parseDate, today } from '@/lib/format';
import { usePageMeta } from '@/lib/page';
import { useLiveAvailability } from '@/features/booking/use-live-availability';
import { ManualBookingDialog } from './manual-booking';
import { useProvider } from './shared';
import { useTeam } from './use-team';

type Booking = Schemas['ProviderBooking'];
type View = 'day' | 'week' | 'month';
const views: View[] = ['day', 'week', 'month'];

const minutes = (clock: string) => Number(clock.slice(0, 2)) * 60 + Number(clock.slice(3, 5));
/** Sunday first, as Indonesian calendars print it. */
const weekStart = (date: string) => addDays(date, -parseDate(date).getUTCDay());

function rangeOf(view: View, date: string): { from: string; to: string } {
  if (view === 'day') return { from: date, to: date };
  if (view === 'week') return { from: weekStart(date), to: addDays(weekStart(date), 6) };
  const first = `${date.slice(0, 8)}01`;
  const d = parseDate(first);
  const last = isoDate(new Date(Date.UTC(d.getUTCFullYear(), d.getUTCMonth() + 1, 0)));
  return { from: weekStart(first), to: addDays(weekStart(last), 6) };
}

function step(view: View, date: string, by: number): string {
  if (view !== 'month') return addDays(date, by * (view === 'day' ? 1 : 7));
  const d = parseDate(date);
  return isoDate(new Date(Date.UTC(d.getUTCFullYear(), d.getUTCMonth() + by, 1)));
}

/** Everything that takes time in a range. The list endpoint answers in pages. */
async function loadAll(providerId: string, staffId: string | undefined, from: string, to: string, signal: AbortSignal): Promise<Booking[]> {
  const out: Booking[] = [];
  for (let page = 1; ; page++) {
    const { data } = await http.GET('/api/providers/{providerId}/bookings', { params: { path: { providerId }, query: { staff_id: staffId, from, to, page, limit: 100 } }, signal });
    if (!data) return out;
    out.push(...data.bookings.filter((b) => b.status !== 'cancelled' && b.status !== 'expired'));
    if (page * 100 >= data.pagination.total) return out;
  }
}

const tones: Partial<Record<Booking['status'], string>> = {
  pending: 'border-ink bg-raised text-ink',
  confirmed: 'border-pen bg-pen-tint text-ink',
  completed: 'border-rule-strong bg-raised text-soft',
  no_show: 'border-num bg-num-tint text-ink'
};

/** Confirmed is what an appointment is; anything else says so, not by colour alone. */
const marks: Partial<Record<Booking['status'], MarkKind>> = { pending: 'empty', completed: 'tick', no_show: 'cross' };

function StateMark({ status }: { status: Booking['status'] }) {
  const kind = marks[status];
  return kind ? <Mark kind={kind} className="mr-1 inline-block size-3 align-[-0.1em]" /> : null;
}

/** Places appointments that overlap next to each other: each gets a lane out of the lanes its group needs. */
export function lanes(day: Pick<Booking, 'id' | 'start_time' | 'end_time'>[]): Map<number, { lane: number; of: number }> {
  const out = new Map<number, { lane: number; of: number }>();
  let group: { id: number; lane: number }[] = [];
  let ends: number[] = []; // when each lane is free again
  const close = () => {
    for (const { id, lane } of group) out.set(id, { lane, of: ends.length });
    group = [];
    ends = [];
  };
  for (const b of [...day].sort((x, y) => minutes(x.start_time) - minutes(y.start_time) || x.id - y.id)) {
    const from = minutes(b.start_time);
    if (ends.every((end) => end <= from)) close();
    const free = ends.findIndex((end) => end <= from);
    const lane = free === -1 ? ends.length : free;
    ends[lane] = minutes(b.end_time);
    group.push({ id: b.id, lane });
  }
  close();
  return out;
}

function Block({ booking, day, start, scale, lane, of }: { booking: Booking; /** Said to those who cannot see the column, when there are several. */ day?: string; start: number; scale: number; lane: number; of: number }) {
  const { t } = useTranslation();
  const from = minutes(booking.start_time);
  const height = (minutes(booking.end_time) - from) * scale;
  const what = [booking.service_name, booking.staff_name].filter(Boolean).join(', ');
  return (
    <Link
      to={`/dashboard/bookings/${booking.id}`}
      viewTransition
      title={`${booking.start_time} ${booking.customer_name}, ${what}`}
      className={cn('absolute overflow-hidden border-[1.5px] px-1.5 py-0.5 text-[0.8125rem] leading-tight font-stretch-[90%] hover:z-10 hover:outline-2 hover:outline-pen focus-visible:z-10', of > 1 && 'px-0.5', tones[booking.status])}
      style={{ top: (from - start) * scale, height: Math.max(height - 2, 20), left: `calc(${(lane / of) * 100}% + 2px)`, width: `calc(${100 / of}% - 4px)` }}
    >
      <span className={cn('block', of > 1 ? 'whitespace-nowrap' : 'truncate')}>
        {day && <span className="sr-only">{formatDate(day, 'full')} </span>}
        <StateMark status={booking.status} />
        <strong className="type-figure">{booking.start_time}</strong> {of === 1 && <span className="font-bold">{booking.customer_name}</span>}
      </span>
      {/* Two at the same time share the width, so the name gets a line of its own. */}
      {of > 1 && <span className={cn('font-bold', height > 34 ? 'block truncate' : 'sr-only')}>{booking.customer_name}</span>}
      <span className={height > (of > 1 ? 54 : 34) ? 'block truncate' : 'sr-only'}>{what}</span>
      <span className="sr-only"> {t(`booking.status.${booking.status}`)}</span>
    </Link>
  );
}

function TimeGrid({ days, bookings, hours, now, timeZone }: { days: string[]; bookings: Booking[]; hours: Schemas['OpeningHours'][]; now: string; timeZone: string }) {
  const { t } = useTranslation();
  const spans = [...bookings.map((b) => [minutes(b.start_time), minutes(b.end_time)]), ...hours.map((h) => [minutes(h.start_time), minutes(h.end_time)])];
  const start = Math.floor(Math.min(9 * 60, ...spans.map((s) => s[0])) / 60) * 60;
  const end = Math.ceil(Math.max(17 * 60, ...spans.map((s) => s[1])) / 60) * 60;
  const scale = 1.25;
  const clock = minutes(clockNow(timeZone));
  const lines = Array.from({ length: (end - start) / 60 + 1 }, (_, i) => start + i * 60);
  const frame = useRef<HTMLDivElement>(null);
  const position = days.indexOf(now);
  useEffect(() => {
    // Where a week does not fit, it opens at today.
    if (frame.current && position > 0) frame.current.scrollLeft = (frame.current.scrollWidth / days.length) * position - 24;
  }, [position, days.length]);
  return (
    <div ref={frame} role="region" aria-label={t('provider.nav.calendar')} tabIndex={0} className="relative overflow-x-auto border-t-2 border-print">
      <div className={cn('grid', days.length > 1 && 'min-w-[42rem]')} style={{ gridTemplateColumns: `3.25rem repeat(${days.length}, minmax(0, 1fr))` }}>
        {days.length > 1 && <div className="sticky left-0 z-20 border-b border-print bg-ground" />}
        {days.map((day) => (
          <h2 key={day} className={cn(days.length === 1 && 'sr-only', 'border-b border-l border-b-print px-2.5 py-2', parseDate(day).getUTCDay() === 0 && 'text-num', day === now && 'bg-tint')}>
            <span className={cn('type-label block', parseDate(day).getUTCDay() === 0 && 'text-num')}><span aria-hidden>{formatDate(day, 'weekdayShort')}</span>
              <span className="sr-only">{formatDate(day, 'weekday')}</span>
            </span>
            <span className="type-figure text-[1.75rem] leading-none">{Number(day.slice(8))}</span>
            {day === now && <span className="sr-only"> ({t('provider.today')})</span>}
          </h2>
        ))}
        <div className="sticky left-0 z-20 bg-ground" style={{ height: (end - start) * scale }}>
          {lines.slice(0, -1).map((m) => (
            <span key={m} className="type-figure absolute right-2 text-[0.8125rem] text-soft" style={{ top: (m - start) * scale + 2 }}>
              {`${String(m / 60).padStart(2, '0')}:00`}
            </span>
          ))}
        </div>
        {days.map((day) => (
          <div key={day} className="relative border-l" style={{ height: (end - start) * scale }}>
            {hours
              .filter((h) => h.day_of_week === parseDate(day).getUTCDay())
              .map((h, i) => (
                <div key={i} aria-hidden className="absolute inset-x-0 bg-raised" style={{ top: (minutes(h.start_time) - start) * scale, height: (minutes(h.end_time) - minutes(h.start_time)) * scale }} />
              ))}
            {lines.slice(1, -1).map((m) => (
              <div key={m} aria-hidden className="absolute inset-x-0 border-t" style={{ top: (m - start) * scale }} />
            ))}
            <DayBlocks bookings={bookings.filter((b) => b.booking_date === day)} day={days.length > 1 ? day : undefined} start={start} scale={scale} />
            {day === now && clock > start && clock < end && <div aria-hidden className="pointer-events-none absolute inset-x-0 border-t-2 border-print" style={{ top: (clock - start) * scale }} />}
          </div>
        ))}
      </div>
    </div>
  );
}

function DayBlocks({ bookings, day, start, scale }: { bookings: Booking[]; day?: string; start: number; scale: number }) {
  const places = lanes(bookings);
  return bookings.map((b) => <Block key={b.id} booking={b} day={day} start={start} scale={scale} {...places.get(b.id)!} />);
}

function MonthGrid({ days, month, bookings, now, onDay }: { days: string[]; month: string; bookings: Booking[]; now: string; onDay: (day: string) => void }) {
  const { t } = useTranslation();
  return (
    <div className="border-t-2 border-print">
      <div aria-hidden className="grid grid-cols-7 border-b border-print">
        {days.slice(0, 7).map((d, i) => (
          <span key={d} className={cn('type-label px-2 py-1.5', i === 0 && 'text-num')}>
            {formatDate(d, 'weekdayShort')}
          </span>
        ))}
      </div>
      <ul className="grid grid-cols-7">
        {days.map((day, i) => {
          const list = bookings.filter((b) => b.booking_date === day);
          return (
            <li key={day} className={cn('min-h-20 border-r border-b nth-[7n]:border-r-0 sm:min-h-28', day.startsWith(month) ? 'bg-raised' : 'bg-transparent')}>
              <button type="button" onClick={() => onDay(day)} className="grid h-full w-full content-start gap-1 p-1.5 text-left hover:bg-tint">
                <span className="sr-only">{`${formatDate(day, 'full')}, ${t('provider.appointmentCount', { count: list.length })}`}</span>
                <span aria-hidden className={cn('type-figure text-xl leading-none', !day.startsWith(month) && 'font-[420] text-soft', i % 7 === 0 && 'text-num', day === now && 'underline decoration-2 underline-offset-4')}>
                  {Number(day.slice(8))}
                </span>
                {list.length > 0 && <span aria-hidden className="type-figure justify-self-start border-[1.5px] border-pen bg-pen-tint px-1.5 text-[0.8125rem] sm:hidden">
                    {list.length}
                  </span>}
                <span aria-hidden className="grid gap-0.5 max-sm:hidden">
                  {list.slice(0, 3).map((b) => (
                    <span key={b.id} className={cn('truncate border px-1 text-[0.8125rem] leading-snug font-stretch-[90%]', tones[b.status])}>
                      <StateMark status={b.status} />
                      {b.start_time} {b.customer_name}
                    </span>
                  ))}
                  {list.length > 3 && <span className="text-[0.8125rem] text-soft">{t('provider.more', { count: list.length - 3 })}</span>}
                </span>
              </button>
            </li>
          );
        })}
      </ul>
    </div>
  );
}

export function CalendarPage() {
  const { t } = useTranslation();
  const provider = useProvider();
  usePageMeta({ title: t('provider.nav.calendar') });
  const [params, setParams] = useSearchParams();
  const [open, setOpen] = useState(false);
  const [turn, setTurn] = useState<'next' | 'back'>();
  const now = today(provider.timezone);
  // A phone shows one day well; a week needs more room.
  const [preferred] = useState<View>(() => (window.matchMedia?.('(min-width: 768px)').matches ? 'week' : 'day'));
  const view = views.find((v) => v === params.get('view')) ?? preferred;
  const date = /^\d{4}-\d{2}-\d{2}$/.test(params.get('date') ?? '') ? params.get('date')! : now;
  const { from, to } = rangeOf(view, date);
  const days: string[] = [];
  for (let d = from; d <= to; d = addDays(d, 1)) days.push(d);
  const path = { providerId: provider.id };
  // Only a business the public can see has live updates.
  const live = useLiveAvailability(provider.status === 'approved' && provider.is_active ? provider.id : '', '/api/providers/{providerId}/bookings');
  const { people, several, nameOf, error: teamError, refetch: refetchTeam } = useTeam();
  const person = people.find((p) => p.id === params.get('staff'));
  // The opening hours behind the appointments: of one person, or of everybody.
  const hours = useQueries({
    queries: (person ? [person] : people.filter((p) => p.is_active)).map((p) => api.queryOptions('get', '/api/providers/{providerId}/staff/{staffId}/hours', { params: { path: { ...path, staffId: p.id } } })),
    combine: (all) => ({
      data: all.every((q) => q.data) && all.length > 0 ? all.flatMap((q) => q.data!.hours) : undefined,
      error: teamError ?? all.find((q) => q.error)?.error ?? null,
      refetch: () => {
        if (teamError) refetchTeam();
        all.forEach((q) => void q.refetch());
      }
    })
  });
  const bookings = useQuery({
    queryKey: ['get', '/api/providers/{providerId}/bookings', 'calendar', provider.id, person?.id, from, to],
    queryFn: ({ signal }) => loadAll(provider.id, person?.id, from, to, signal),
    refetchInterval: live ? 300_000 : 60_000,
    placeholderData: (previous) => previous
  });
  const go = (next: { view?: View; date?: string; staff?: string }) => {
    setTurn(next.date && next.date !== date && !next.view ? (next.date > date ? 'next' : 'back') : undefined);
    const { staff, ...rest } = { view, date, staff: person?.id, ...next };
    setParams(staff ? { ...rest, staff } : rest);
  };
  const title = view === 'day' ? formatDate(date, 'day') : view === 'month' ? formatDate(date, 'monthYear') : `${formatDate(from, 'short')} – ${formatDate(to, 'short')}`;
  return (
    <>
      <PageHeader title={t('provider.nav.calendar')} action={<Button onClick={() => setOpen(true)}>{t('provider.manualAction')}</Button>} className="mb-6" />
      <div className="mb-5 flex flex-wrap items-center gap-x-6 gap-y-3">
        <div className="flex min-w-0 items-center gap-1 max-sm:w-full">
          <Button variant="quiet" size="icon" className="-ml-3" aria-label={t('provider.earlier')} onClick={() => go({ date: step(view, date, -1) })}>
            <ChevronLeft aria-hidden />
          </Button>
          <p aria-live="polite" className="type-heading min-w-0 text-center first-letter:uppercase max-sm:flex-1 sm:min-w-64">
            {title}
          </p>
          <Button variant="quiet" size="icon" aria-label={t('provider.later')} onClick={() => go({ date: step(view, date, 1) })}>
            <ChevronRight aria-hidden />
          </Button>
        </div>
        <div role="group" aria-label={t('provider.view')} className="sm:ml-auto">
          <ChoiceRow className="flex-nowrap">
            {views.map((v) => (
              <button key={v} type="button" aria-pressed={v === view} onClick={() => go({ view: v })} className={choice}>
                {t(`provider.views.${v}`)}
              </button>
            ))}
          </ChoiceRow>
        </div>
        <Button variant="quiet" onClick={() => go({ date: now })}>
          {t('provider.today')}
        </Button>
        {several && (
          <Select aria-label={t('team.person')} className="w-auto max-w-48" value={person?.id ?? ''} onChange={(e) => go({ staff: e.target.value })}>
            <option value="">{t('team.everybody')}</option>
            {people.map((m) => (
              <option key={m.id} value={m.id}>
                {nameOf(m)}
              </option>
            ))}
          </Select>
        )}
      </div>
      {(bookings.isPending || (!hours.data && !hours.error)) && <Loading rows={8} className="h-16" />}
      {(bookings.error ?? hours.error) && (
        <LoadError
          error={bookings.error ?? hours.error}
          retry={() => {
            void bookings.refetch();
            hours.refetch();
          }}
        />
      )}
      {bookings.data && hours.data && (
        <div data-turn={turn} className="overflow-x-clip">
          <div key={`${view} ${from}`} className="turns">
            <div className={cn('transition-opacity duration-(--t-state)', bookings.isPlaceholderData && 'opacity-55')}>
              {view === 'month' ? (
                <MonthGrid days={days} month={date.slice(0, 7)} bookings={bookings.data} now={now} onDay={(day) => go({ view: 'day', date: day })} />
              ) : (
                <TimeGrid days={days} bookings={bookings.data} hours={hours.data} now={now} timeZone={provider.timezone} />
              )}
            </div>
          </div>
        </div>
      )}
      <ManualBookingDialog open={open} onClose={() => setOpen(false)} date={date < now ? now : date} />
    </>
  );
}
