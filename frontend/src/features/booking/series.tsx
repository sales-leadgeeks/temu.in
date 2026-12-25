import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { api, type Schemas } from '@/api/client';
import { ApiError } from '@/api/errors';
import { Alert, ErrorAlert, LoadError, Loading, useErrorText } from '@/components/ui/feedback';
import { Field, Select } from '@/components/ui/form';
import { Card } from '@/components/ui/layout';
import { cn } from '@/lib/cn';
import { formatDate, formatDeadline, rupiah } from '@/lib/format';
import { BookingBadge } from './status';

type Booking = Schemas['CustomerBooking'];
export type Scope = 'one' | 'following';

/** The appointments a booking repeats with. */
export function useSeries(booking: Booking) {
  const { data } = api.useQuery('get', '/api/bookings/{bookingId}/series', { params: { path: { bookingId: booking.id } } }, { enabled: booking.series_id !== undefined });
  const all = data?.bookings ?? [];
  // This one and everything after it that can still change.
  const following = all.filter((b) => (b.status === 'pending' || b.status === 'confirmed') && Date.parse(b.starts_at) >= Date.parse(booking.starts_at));
  return { all, following };
}

export function SeriesCard({ booking }: { booking: Booking }) {
  const { t } = useTranslation();
  const { all } = useSeries(booking);
  if (all.length < 2) return null;
  return (
    <Card>
      <h2 className="text-lg font-bold">{t('series.title')}</h2>
      <ul className="mt-2 divide-y">
        {all.map((b) => (
          <li key={b.id} className={cn('flex flex-wrap items-center gap-x-4 gap-y-1 py-2', b.id === booking.id && 'font-bold')}>
            <span className="min-w-0 flex-1 basis-48">
              {b.id === booking.id ? (
                <span aria-current="true">{`${formatDate(b.booking_date, 'full')}, ${b.start_time}`}</span>
              ) : (
                <Link to={`/bookings/${b.id}`} className="font-semibold text-brand hover:underline">
                  {`${formatDate(b.booking_date, 'full')}, ${b.start_time}`}
                </Link>
              )}
              {b.status === 'pending' && b.expires_at && (
                <span className="block text-sm font-normal text-ink-soft">{t('series.payBefore', { deadline: `${formatDeadline(b.expires_at, b.timezone)} ${b.timezone_label}` })}</span>
              )}
            </span>
            <BookingBadge status={b.status} />
          </li>
        ))}
      </ul>
    </Card>
  );
}

/** Asks whether a change is for this appointment only. Hidden when nothing follows it. */
export function ScopeChoice({ count, value, onChange }: { count: number; value: Scope; onChange: (scope: Scope) => void }) {
  const { t } = useTranslation();
  if (count < 2) return null;
  return (
    <fieldset className="grid gap-2">
      <legend className="mb-1 font-semibold">{t('series.scope')}</legend>
      {(['one', 'following'] as const).map((scope) => (
        <label key={scope} className="flex min-h-11 cursor-pointer items-center gap-3 rounded-lg border border-line-strong px-3 has-checked:border-brand has-checked:bg-brand-soft has-focus-visible:outline-3 has-focus-visible:outline-brand">
          <input type="radio" name="scope" className="size-4 accent-brand" checked={value === scope} onChange={() => onChange(scope)} />
          {t(`series.scopes.${scope}`, { count })}
        </label>
      ))}
    </fieldset>
  );
}

/** The dates a refused series names, each with its reason. */
export function SeriesError({ error }: { error: unknown }) {
  const { t } = useTranslation();
  const errorText = useErrorText();
  if (!(error instanceof ApiError) || error.code !== 'series_conflict' || !Array.isArray(error.details)) return <ErrorAlert error={error} />;
  return (
    <Alert tone="error" title={errorText(error)}>
      <ul className="mt-1 list-disc pl-5">
        {(error.details as { date: string; code: string }[]).map((c) => (
          <li key={c.date}>{`${formatDate(c.date, 'full')}: ${t(`series.reason.${reason(c.code)}`)}`}</li>
        ))}
      </ul>
    </Alert>
  );
}

const reason = (code = '') => (code === 'slot_taken' ? 'taken' : code === 'slot_too_far' ? 'tooFar' : code === 'reschedule_limit' ? 'limit' : code === 'slot_too_soon' ? 'tooSoon' : 'closed');

export interface Repeat {
  every: 1 | 2;
  count: number;
}

/** "1x4" in the address: every week, four appointments. */
export function parseRepeat(raw: string | null): Repeat | null {
  const m = /^([12])x(\d{1,2})$/.exec(raw ?? '');
  const count = Number(m?.[2]);
  return m && count >= 2 && count <= 12 ? { every: Number(m[1]) as 1 | 2, count } : null;
}

interface PickerProps {
  provider: Schemas['ProviderPage'];
  service: Schemas['Service'];
  staffId?: string;
  slot: Schemas['TimeSlot'];
  repeat: Repeat | null;
  onRepeat: (raw?: string) => void;
  /** Dates the customer left out. */
  skipped: Set<string>;
  onSkip: (skipped: Set<string>) => void;
}

/** Checks which dates of a series are free. The first one is the booking itself. */
export function usePreview({ provider, service, staffId, slot, repeat }: Omit<PickerProps, 'onRepeat' | 'skipped' | 'onSkip'>) {
  return api.useQuery(
    'post',
    '/api/bookings/series/preview',
    { body: { provider_id: provider.id, service_id: service.id, staff_id: staffId, slot, every_weeks: repeat?.every ?? 1, count: repeat?.count ?? 2 } },
    { enabled: repeat !== null, staleTime: 0, refetchInterval: 60_000 }
  );
}

export function RepeatPicker({ preview, due, ...props }: PickerProps & { preview: ReturnType<typeof usePreview>; /** What the first appointment costs now. */ due: number }) {
  const { t } = useTranslation();
  const { service, repeat, onRepeat, skipped, onSkip } = props;
  return (
    <div className="grid gap-4 rounded-xl border p-4">
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('series.repeat')}>
          {(p) => (
            <Select {...p} value={repeat?.every ?? ''} onChange={(e) => onRepeat(e.target.value ? `${e.target.value}x${repeat?.count ?? 4}` : undefined)}>
              <option value="">{t('series.never')}</option>
              <option value="1">{t('series.weekly')}</option>
              <option value="2">{t('series.fortnightly')}</option>
            </Select>
          )}
        </Field>
        {repeat && (
          <Field label={t('series.count')}>
            {(p) => (
              <Select {...p} value={repeat.count} onChange={(e) => onRepeat(`${repeat.every}x${e.target.value}`)}>
                {Array.from({ length: 11 }, (_, i) => i + 2).map((n) => (
                  <option key={n} value={n}>
                    {t('series.times', { count: n })}
                  </option>
                ))}
              </Select>
            )}
          </Field>
        )}
      </div>
      {repeat && preview.isPending && <Loading rows={2} className="h-10" />}
      {repeat && preview.error && <LoadError error={preview.error} retry={() => void preview.refetch()} />}
      {repeat && preview.data && (
        <fieldset>
          <legend className="mb-1 font-semibold">{t('series.dates')}</legend>
          <ul className="divide-y">
            {preview.data.occurrences.map((o, i) => (
              <li key={o.date}>
                <label className="flex min-h-11 items-center gap-3 py-1">
                  <input
                    type="checkbox"
                    className="size-5 shrink-0 accent-brand"
                    checked={o.available && !skipped.has(o.date)}
                    // The first one is the appointment chosen above.
                    disabled={i === 0 || !o.available}
                    onChange={(e) => {
                      const next = new Set(skipped);
                      if (e.target.checked) next.delete(o.date);
                      else next.add(o.date);
                      onSkip(next);
                    }}
                  />
                  <span className={cn('min-w-0', !o.available && 'text-ink-soft line-through')}>{`${formatDate(o.date, 'full')}, ${o.start_time}`}</span>
                  {!o.available && <span className="text-sm font-semibold text-holiday">{t(`series.reason.${reason(o.code)}`)}</span>}
                </label>
              </li>
            ))}
          </ul>
        </fieldset>
      )}
      {repeat && service.price > 0 && <p className="text-[0.95rem] text-ink-soft">{t('series.payment', { price: due ? rupiah(due) : t('common.free') })}</p>}
    </div>
  );
}
