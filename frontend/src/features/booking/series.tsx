import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { api, type Schemas } from '@/api/client';
import { ApiError } from '@/api/errors';
import { Alert, ErrorAlert, LoadError, Loading, useErrorText } from '@/components/ui/feedback';
import { Checkbox, Field, Select } from '@/components/ui/form';
import { Section } from '@/components/ui/layout';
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
    <Section title={t('series.title')}>
      <ul className="-mt-4">
        {all.map((b) => (
          <li key={b.id} className={cn('flex flex-wrap items-center gap-x-4 gap-y-1 border-b py-3 last:border-0', b.id === booking.id && 'font-bold')}>
            <span className="min-w-0 flex-1 basis-48">
              {b.id === booking.id ? (
                <span aria-current="true">{`${formatDate(b.booking_date, 'full')}, ${b.start_time}`}</span>
              ) : (
                <Link to={`/bookings/${b.id}`} viewTransition className="link">
                  {`${formatDate(b.booking_date, 'full')}, ${b.start_time}`}
                </Link>
              )}
              {b.status === 'pending' && b.expires_at && (
                <span className="block type-small font-normal text-soft">{t('series.payBefore', { deadline: `${formatDeadline(b.expires_at, b.timezone)} ${b.timezone_label}` })}</span>
              )}
            </span>
            <BookingBadge plain status={b.status} />
          </li>
        ))}
      </ul>
    </Section>
  );
}

/** Asks whether a change is for this appointment only. Hidden when nothing follows it. */
export function ScopeChoice({ count, value, onChange }: { count: number; value: Scope; onChange: (scope: Scope) => void }) {
  const { t } = useTranslation();
  if (count < 2) return null;
  return (
    <fieldset>
      <legend className="type-label pb-1">{t('series.scope')}</legend>
      {(['one', 'following'] as const).map((scope) => (
        <Checkbox key={scope} type="radio" name="scope" checked={value === scope} onChange={() => onChange(scope)} label={t(`series.scopes.${scope}`, { count })} />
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
      <ul className="mt-1 grid gap-1">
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
    <div className="grid gap-5">
      <div className="grid gap-5 sm:grid-cols-2">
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
          <legend className="type-label pb-1">{t('series.dates')}</legend>
          <ul className="border-t">
            {preview.data.occurrences.map((o, i) => (
              <li key={o.date} className="border-b">
                <Checkbox
                  checked={o.available && !skipped.has(o.date)}
                  // The first one is the appointment chosen before.
                  disabled={i === 0 || !o.available}
                  onChange={(e) => {
                    const next = new Set(skipped);
                    if (e.target.checked) next.delete(o.date);
                    else next.add(o.date);
                    onSkip(next);
                  }}
                  label={
                    <>
                      <span className={cn(i === 0 && 'text-ink', !o.available && 'line-through')}>{`${formatDate(o.date, 'full')}, ${o.start_time}`}</span>
                      {!o.available && <span className="font-medium text-num"> {t(`series.reason.${reason(o.code)}`)}</span>}
                    </>
                  }
                />
              </li>
            ))}
          </ul>
        </fieldset>
      )}
      {repeat && service.price > 0 && <p className="text-soft">{t('series.payment', { price: due ? rupiah(due) : t('common.free') })}</p>}
    </div>
  );
}
