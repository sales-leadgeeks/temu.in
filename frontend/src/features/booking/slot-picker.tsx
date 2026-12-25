import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { type ComponentProps, type CSSProperties, useEffect, useRef, useState } from 'react';
import { DayPicker } from 'react-day-picker';
import { enGB, id as indonesian } from 'react-day-picker/locale';
import { useTranslation } from 'react-i18next';
import { http, type Schemas } from '@/api/client';
import { Loading, LoadError } from '@/components/ui/feedback';
import { choice } from '@/components/ui/form';
import { cn } from '@/lib/cn';
import { addDays, formatDate, today } from '@/lib/format';
import { currentLanguage } from '@/lib/i18n';
import { farewell, useFreeTimes } from './slot-times';
import { availabilityPath, useLiveAvailability } from './use-live-availability';

type Slot = Schemas['TimeSlot'];

// The calendar works with the browser's own dates; only year, month and day
// matter, so they are converted without a time zone.
const toLocal = (date: string) => new Date(Number(date.slice(0, 4)), Number(date.slice(5, 7)) - 1, Number(date.slice(8, 10)));
const fromLocal = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;

/** What the times are for: a service, with one person or anyone, or a booking that is being moved. */
type Purpose = { serviceId: string; staffId?: string } | { bookingId: number; scope: 'one' | 'following' };

const loadDays = async (providerId: string, purpose: Purpose, range: { from: string; to: string }) => {
  const { data } =
    'bookingId' in purpose
      ? await http.GET('/api/bookings/{bookingId}/days', { params: { path: { bookingId: purpose.bookingId }, query: { ...range, scope: purpose.scope } } })
      : await http.GET('/api/providers/{providerId}/availability/days', { params: { path: { providerId }, query: { ...range, service_id: purpose.serviceId, staff_id: purpose.staffId } } });
  return data!.days;
};

const loadSlots = async (providerId: string, purpose: Purpose, date: string) => {
  const { data } =
    'bookingId' in purpose
      ? await http.GET('/api/bookings/{bookingId}/slots', { params: { path: { bookingId: purpose.bookingId }, query: { date, scope: purpose.scope } } })
      : await http.GET('/api/providers/{providerId}/availability', { params: { path: { providerId }, query: { date, service_id: purpose.serviceId, staff_id: purpose.staffId } } });
  return data!.slots;
};

interface Props {
  providerId: string;
  purpose: Purpose;
  timezone: string;
  timezoneLabel: string;
  maxAdvanceDays: number;
  date?: string;
  slot?: Slot;
  onDate: (date: string) => void;
  onSlot: (slot: Slot) => void;
}

/** A new sheet for every month, so that it can come from the side it lies on. */
function MonthGrid(props: ComponentProps<'table'>) {
  return <table key={props['aria-label']} {...props} />;
}

/** A month in which only days with free slots can be chosen, and the slots of the chosen day. */
export function SlotPicker({ providerId, purpose, timezone, timezoneLabel, maxAdvanceDays, date, slot, onDate, onSlot }: Props) {
  const { t } = useTranslation();
  const now = today(timezone);
  const live = useLiveAvailability(providerId);
  const last = addDays(now, maxAdvanceDays);
  const [month, setMonth] = useState(() => toLocal(date ?? now));
  const [turn, setTurn] = useState<'next' | 'back'>();
  const from = fromLocal(new Date(month.getFullYear(), month.getMonth(), 1));
  const to = fromLocal(new Date(month.getFullYear(), month.getMonth() + 1, 0));
  const range = { from: from < now ? now : from, to };
  const days = useQuery({
    queryKey: ['get', availabilityPath, 'days', providerId, purpose, range],
    queryFn: () => loadDays(providerId, purpose, range),
    placeholderData: keepPreviousData,
    refetchInterval: live ? 300_000 : 60_000
  });
  const free = new Set(days.data?.filter((d) => d.free_slots > 0).map((d) => d.date));
  const slots = useQuery({
    queryKey: ['get', availabilityPath, 'slots', providerId, purpose, date],
    queryFn: () => loadSlots(providerId, purpose, date ?? now),
    enabled: Boolean(date),
    refetchInterval: live ? 300_000 : 30_000
  });
  const times = useFreeTimes(slots.data, date);
  const day = useRef<HTMLHeadingElement>(null);
  const picked = useRef(false);
  useEffect(() => {
    // On a phone the times stand below the calendar, out of sight, and tapping a day would seem to do nothing.
    if (!picked.current || !date) return;
    picked.current = false;
    if (window.matchMedia?.('(max-width: 767px)').matches) day.current?.scrollIntoView?.({ behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth', block: 'start' });
  }, [date]);
  const parts: [string, (hour: number) => boolean][] = [
    [t('booking.morning'), (h) => h < 11],
    [t('booking.midday'), (h) => h >= 11 && h < 15],
    [t('booking.afternoon'), (h) => h >= 15 && h < 18],
    [t('booking.evening'), (h) => h >= 18]
  ];

  return (
    <div className="grid items-start gap-x-10 gap-y-7 md:grid-cols-[auto_1fr]">
      <div className="-mx-2 overflow-x-clip px-2" data-turn={turn}>
        <DayPicker
          mode="single"
          locale={currentLanguage() === 'en' ? enGB : indonesian}
          weekStartsOn={0}
          month={month}
          onMonthChange={(next) => {
            setTurn(next > month ? 'next' : 'back');
            setMonth(next);
          }}
          today={toLocal(now)}
          startMonth={toLocal(now)}
          endMonth={toLocal(last)}
          selected={date ? toLocal(date) : undefined}
          onSelect={(d) => {
            if (!d) return;
            picked.current = true;
            onDate(fromLocal(d));
          }}
          disabled={(d) => days.isPending || days.isPlaceholderData || !free.has(fromLocal(d))}
          modifiers={{ sunday: { dayOfWeek: [0] } }}
          components={{ MonthGrid }}
          // The wall calendar every shop has: lines between the days, and Sundays in red.
          classNames={{
            root: 'md:w-fit',
            months: 'relative',
            month_caption: 'type-heading flex h-11 items-center first-letter:uppercase',
            nav: 'absolute top-0 right-0 z-1 flex',
            button_previous: 'grid size-11 place-items-center text-pen hover:bg-tint aria-disabled:pointer-events-none aria-disabled:text-rule',
            button_next: 'grid size-11 place-items-center text-pen hover:bg-tint aria-disabled:pointer-events-none aria-disabled:text-rule',
            chevron: 'size-5 fill-current',
            month_grid: 'turns w-full table-fixed border-collapse border-t-2 border-print',
            weekday: 'type-label h-8 border-b border-print first:text-num',
            day: 'type-figure border-b p-0 text-center text-lg [&:not(:first-child)]:border-l [&[data-disabled=true]]:font-[420] [&[data-disabled=true]]:text-soft',
            day_button: 'grid h-12 w-full place-items-center text-pen enabled:hover:bg-tint focus-visible:relative focus-visible:z-1 disabled:pointer-events-none disabled:text-inherit md:size-11.5',
            today: '[&>button]:underline [&>button]:decoration-current [&>button]:decoration-2 [&>button]:underline-offset-4',
            selected: '[&>button]:bg-pen! [&>button]:text-on-pen!'
          }}
          modifiersClassNames={{ sunday: '[&[data-disabled=true]]:text-num!' }}
          labels={{ labelNext: () => t('booking.nextMonth'), labelPrevious: () => t('booking.previousMonth') }}
        />
        {days.error && <LoadError error={days.error} retry={() => void days.refetch()} />}
        {days.data && !days.isPlaceholderData && free.size === 0 && <p className="mt-3 max-w-xs text-soft">{t('booking.monthFull')}</p>}
      </div>

      <div>
        {/* One sentence, not every time of the day. */}
        <p role="status" className="sr-only">
          {date && slots.data ? t('booking.freeCount', { count: slots.data.length, day: formatDate(date, 'day') }) : ''}
        </p>
        {!date && <p className="text-soft md:pt-2.5">{t('booking.pickDay')}</p>}
        {date && (
          <>
            <h3 ref={day} className="type-name scroll-mt-20 md:pt-2">{formatDate(date, 'full')}</h3>
            <p className="mb-4 type-small text-soft">{t('booking.zoneNote', { zone: timezoneLabel })}</p>
            {slots.isPending && <Loading rows={2} className="h-16" />}
            {slots.error && <LoadError error={slots.error} retry={() => void slots.refetch()} />}
            {slots.data && times.length === 0 && <p>{t('booking.dayFull')}</p>}
            {parts.map(([label, inPart]) => {
              const group = times.filter(({ slot: s }) => inPart(Number(s.start_time.slice(0, 2))));
              if (group.length === 0) return null;
              return (
                <fieldset key={label} className="arrives mb-5">
                  <legend className="type-label pb-1.5">{label}</legend>
                  <div className="grid grid-cols-[repeat(auto-fill,minmax(4.75rem,1fr))] pt-px pl-px">
                    {group.map(({ slot: s, taken }) =>
                      taken ? (
                        <span key={s.start_time} aria-hidden className="type-figure taken -mt-px -ml-px grid min-h-11 place-items-center border border-rule text-lg" style={{ '--farewell': `${farewell}ms` } as CSSProperties}>
                          {s.start_time}
                        </span>
                      ) : (
                        // A button and not one of several radios: choosing goes on to the next
                        // question, and that must not happen while the arrow keys pass by.
                        <button key={s.start_time} type="button" name="slot" aria-pressed={slot?.date === s.date && slot.start_time === s.start_time} onClick={() => onSlot(s)} className={cn(choice, 'type-figure place-items-center px-2 text-lg')}>
                          {s.start_time}
                        </button>
                      )
                    )}
                  </div>
                </fieldset>
              );
            })}
          </>
        )}
      </div>
    </div>
  );
}
