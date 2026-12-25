import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { DayPicker } from 'react-day-picker';
import { enGB, id as indonesian } from 'react-day-picker/locale';
import { useTranslation } from 'react-i18next';
import { http, type Schemas } from '@/api/client';
import { LoadError, Skeleton } from '@/components/ui/feedback';
import { cn } from '@/lib/cn';
import { addDays, formatDate, today } from '@/lib/format';
import { currentLanguage } from '@/lib/i18n';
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

// Seven columns have to fit a 360 px wide phone.
const dayStyle = 'grid size-[min(2.75rem,calc((100vw-4.25rem)/7))] place-items-center rounded-lg font-semibold hover:bg-brand-soft disabled:pointer-events-none';

/** A month in which only days with free slots can be chosen, and the slots of the chosen day. */
export function SlotPicker({ providerId, purpose, timezone, timezoneLabel, maxAdvanceDays, date, slot, onDate, onSlot }: Props) {
  const { t } = useTranslation();
  const now = today(timezone);
  const live = useLiveAvailability(providerId);
  const last = addDays(now, maxAdvanceDays);
  const [month, setMonth] = useState(() => toLocal(date ?? now));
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
  const parts: [string, (hour: number) => boolean][] = [
    [t('booking.morning'), (h) => h < 11],
    [t('booking.midday'), (h) => h >= 11 && h < 15],
    [t('booking.afternoon'), (h) => h >= 15 && h < 18],
    [t('booking.evening'), (h) => h >= 18]
  ];

  return (
    <div className="grid items-start gap-6 md:grid-cols-[auto_1fr]">
      <div className="justify-self-center">
        <DayPicker
          mode="single"
          locale={currentLanguage() === 'en' ? enGB : indonesian}
          weekStartsOn={0}
          month={month}
          onMonthChange={setMonth}
          today={toLocal(now)}
          startMonth={toLocal(now)}
          endMonth={toLocal(last)}
          selected={date ? toLocal(date) : undefined}
          onSelect={(d) => d && onDate(fromLocal(d))}
          disabled={(d) => days.isPending || days.isPlaceholderData || !free.has(fromLocal(d))}
          modifiers={{ sunday: { dayOfWeek: [0] } }}
          classNames={{
            root: 'w-fit rounded-2xl border bg-surface p-3 max-sm:border-0 max-sm:p-0',
            months: 'relative',
            month_caption: 'flex h-11 items-center px-2 text-lg font-bold capitalize',
            nav: 'absolute top-0 right-0 flex',
            button_previous: 'grid size-11 place-items-center rounded-lg text-brand hover:bg-brand-soft aria-disabled:opacity-30',
            button_next: 'grid size-11 place-items-center rounded-lg text-brand hover:bg-brand-soft aria-disabled:opacity-30',
            chevron: 'size-5 fill-current',
            weekday: 'h-8 text-xs font-bold first:text-holiday',
            day: 'p-0 text-center tabular-nums [&[data-disabled=true]]:text-ink-soft/45',
            day_button: dayStyle,
            today: '[&>button]:underline [&>button]:decoration-sun [&>button]:decoration-3 [&>button]:underline-offset-4',
            selected: '[&>button]:bg-brand! [&>button]:text-on-brand!'
          }}
          modifiersClassNames={{ sunday: 'text-holiday' }}
          labels={{ labelNext: () => t('booking.nextMonth'), labelPrevious: () => t('booking.previousMonth') }}
        />
        {days.error && <LoadError error={days.error} retry={() => void days.refetch()} />}
        {days.data && !days.isPlaceholderData && free.size === 0 && <p className="mt-2 max-w-xs text-sm text-ink-soft">{t('booking.monthFull')}</p>}
      </div>

      <div aria-live="polite">
        {!date && <p className="text-ink-soft">{t('booking.pickDay')}</p>}
        {date && (
          <>
            <h3 className="font-bold">{formatDate(date, 'full')}</h3>
            <p className="mb-3 text-sm text-ink-soft">{t('booking.zoneNote', { zone: timezoneLabel })}</p>
            {slots.isPending && <Skeleton className="h-40" />}
            {slots.error && <LoadError error={slots.error} retry={() => void slots.refetch()} />}
            {slots.data?.length === 0 && <p>{t('booking.dayFull')}</p>}
            {slots.data &&
              parts.map(([label, inPart]) => {
                const group = slots.data.filter((s) => inPart(Number(s.start_time.slice(0, 2))));
                if (group.length === 0) return null;
                return (
                  <fieldset key={label} className="mb-4">
                    <legend className="mb-2 text-sm font-semibold text-ink-soft">{label}</legend>
                    <div className="grid grid-cols-[repeat(auto-fill,minmax(5.5rem,1fr))] gap-2">
                      {group.map((s) => (
                        <label
                          key={s.start_time}
                          className={cn(
                            'grid min-h-11 cursor-pointer place-items-center rounded-lg border border-line-strong bg-surface font-semibold tabular-nums hover:border-brand has-checked:border-brand has-checked:bg-brand has-checked:text-on-brand',
                            'has-focus-visible:outline-3 has-focus-visible:outline-offset-2 has-focus-visible:outline-brand'
                          )}
                        >
                          <input type="radio" name="slot" className="sr-only" checked={slot?.date === s.date && slot.start_time === s.start_time} onChange={() => onSlot(s)} />
                          {s.start_time}
                        </label>
                      ))}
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
