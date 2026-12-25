import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { toast } from 'sonner';
import { api, type Schemas } from '@/api/client';
import { errorCode } from '@/api/errors';
import { DateCell } from '@/components/date-block';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import { Alert, EmptyState, ErrorAlert, LoadError, Loading } from '@/components/ui/feedback';
import { Field, Input, Select } from '@/components/ui/form';
import { Pagination, Section } from '@/components/ui/layout';
import { Status, type Tone } from '@/components/ui/mark';
import { VerifyNotice } from '@/features/auth/verify-notice';
import { cn } from '@/lib/cn';
import { formatDate } from '@/lib/format';
import { refreshPaths } from '@/lib/query';
import { useSession } from '@/lib/session';

type Entry = Schemas['WaitlistEntry'];

/** The parts of a day, as the time picker groups them. */
const parts = {
  all: ['00:00', '24:00'],
  morning: ['00:00', '12:00'],
  midday: ['11:00', '16:00'],
  afternoon: ['15:00', '19:00'],
  evening: ['18:00', '24:00']
} as const;
type Part = keyof typeof parts;

interface JoinProps {
  provider: Schemas['ProviderPage'];
  serviceId: string;
  person?: Schemas['StaffPerson'];
  date?: string;
  first: string;
  last: string;
  /** Where signing in returns to. */
  here: string;
  /** The day has free times after all. */
  onFree: (date: string) => void;
}

/** Offers the waitlist to a customer who finds no suitable time. */
export function JoinWaitlist(props: JoinProps) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  return (
    <div className="mt-9 flex flex-wrap items-center justify-between gap-x-8 gap-y-3 border-t pt-5">
      <div>
        <h3 className="font-bold">{t('waitlist.question')}</h3>
        <p className="measure text-soft">{t('waitlist.explain')}</p>
      </div>
      <Button variant="secondary" onClick={() => setOpen(true)}>
        {t('waitlist.join')}
      </Button>
      <Dialog open={open} onClose={() => setOpen(false)} title={t('waitlist.join')} description={t('waitlist.how')}>
        {open && <JoinForm {...props} onClose={() => setOpen(false)} />}
      </Dialog>
    </div>
  );
}

function JoinForm({ provider, serviceId, person, date, first, last, here, onFree, onClose }: JoinProps & { onClose: () => void }) {
  const { t } = useTranslation();
  const { status, account } = useSession();
  const [day, setDay] = useState(date ?? '');
  const [part, setPart] = useState<Part>('all');
  const join = api.useMutation('post', '/api/waitlist', {
    onSuccess: () => {
      toast.success(t('waitlist.joined'));
      void refreshPaths('/api/waitlist');
      onClose();
    },
    onError: (error: unknown) => {
      if (errorCode(error) !== 'waitlist_not_needed') return;
      void refreshPaths('/api/providers/{providerId}/availability');
    }
  });
  if (status === 'guest') {
    return (
      <Alert
        title={t('booking.signInTitle')}
        action={
          <Button asChild>
            <Link to={`/login?next=${encodeURIComponent(here)}`}>{t('nav.signIn')}</Link>
          </Button>
        }
      >
        {t('waitlist.signIn')}
      </Alert>
    );
  }
  if (account && !account.is_verified) return <VerifyNotice reason={t('auth.verify.reasonBooking')} />;
  const free = errorCode(join.error) === 'waitlist_not_needed';
  return (
    <form
      className="grid gap-5"
      onSubmit={(e) => {
        e.preventDefault();
        const [from_time, to_time] = parts[part];
        join.mutate({ body: { provider_id: provider.id, service_id: serviceId, staff_id: person?.id, date: day, from_time, to_time } });
      }}
    >
      <Field label={t('booking.date')}>{(p) => <Input {...p} type="date" required min={first} max={last} value={day} onChange={(e) => setDay(e.target.value)} />}</Field>
      <Field label={t('waitlist.part')}>
        {(p) => (
          <Select {...p} value={part} onChange={(e) => setPart(e.target.value as Part)}>
            {(Object.keys(parts) as Part[]).map((k) => (
              <option key={k} value={k}>
                {t(`waitlist.parts.${k}`)}
              </option>
            ))}
          </Select>
        )}
      </Field>
      {person?.name && <p className="text-soft">{t('waitlist.with', { name: person.name })}</p>}
      <ErrorAlert error={join.error} />
      {free ? (
        <Button
          onClick={() => {
            onFree(day);
            onClose();
          }}
        >
          {t('waitlist.showTimes')}
        </Button>
      ) : (
        <Button type="submit" busy={join.isPending}>
          {t('waitlist.submit')}
        </Button>
      )}
    </form>
  );
}

const tones: Record<Schemas['WaitlistStatus'], Tone> = { waiting: 'open', offered: 'wait', accepted: 'neutral', missed: 'neutral', left: 'neutral', ended: 'neutral' };

const wholeDay = (e: Pick<Entry, 'from_time' | 'to_time'>) => e.from_time === '00:00' && e.to_time === '24:00';

/** What the customer waits for. */
export function WaitlistTab({ page, onPage }: { page: number; onPage: (page: number) => void }) {
  const { t } = useTranslation();
  const { data, error, isPending, refetch } = api.useQuery('get', '/api/waitlist', { params: { query: { page, limit: 10 } } }, { refetchInterval: 60_000 });
  const leave = api.useMutation('delete', '/api/waitlist/{entryId}', { onSuccess: () => void refreshPaths('/api/waitlist', '/api/bookings') });
  return (
    <>
      {isPending && <Loading className="h-28" />}
      {error && <LoadError error={error} retry={() => void refetch()} />}
      <ErrorAlert error={leave.error} className="mb-3" />
      {data?.entries.length === 0 && <EmptyState title={t('waitlist.empty')}>{t('waitlist.emptyBody')}</EmptyState>}
      <ul className={cn(data?.entries.length && 'border-t-2 border-print')}>
        {data?.entries.map((e) => (
          <li key={e.id} className="flex items-start gap-4 border-b py-4 sm:gap-6">
            <DateCell date={e.date} />
            <div className="flex min-w-0 flex-1 flex-wrap items-center justify-between gap-x-6 gap-y-3">
              <div className="min-w-0 flex-1 basis-60">
                <h2 className="type-name">
                  {e.service_name}, <Link to={`/p/${e.provider_slug}`} viewTransition className="link">{e.provider_name}</Link>
                </h2>
                <p className="text-soft">{[wholeDay(e) ? t('waitlist.parts.all') : `${e.from_time}–${e.to_time}`, e.staff_name].filter(Boolean).join(', ')}</p>
                <Status plain tone={tones[e.status]} className="mt-1">
                  {t(`waitlist.status.${e.status}`)}
                </Status>
              </div>
              {e.status === 'offered' && (
                <Button asChild>
                  <Link to={`/bookings/${e.booking_id}`}>{t('waitlist.seeOffer')}</Link>
                </Button>
              )}
              {e.status === 'waiting' && (
                <Button variant="dangerQuiet" busy={leave.isPending && leave.variables.params.path.entryId === e.id} onClick={() => leave.mutate({ params: { path: { entryId: e.id } } })}>
                  {t('waitlist.leave')}
                </Button>
              )}
            </div>
          </li>
        ))}
      </ul>
      {data && <Pagination meta={data.pagination} onPage={onPage} />}
    </>
  );
}

/** Who waits for a time, for the owner. Hidden while nobody does. */
export function ProviderWaitlist({ providerId }: { providerId: string }) {
  const { t } = useTranslation();
  const [page, setPage] = useState(1);
  const { data } = api.useQuery('get', '/api/providers/{providerId}/waitlist', { params: { path: { providerId }, query: { page, limit: 10 } } }, { refetchInterval: 60_000 });
  if (!data?.pagination.total) return null;
  return (
    <Section title={t('waitlist.title')} className="mt-14">
      <p className="measure text-soft">{t('waitlist.ownerHint')}</p>
      <ul className="border-t">
        {data.entries.map((e) => (
          <li key={e.id} className="flex flex-wrap items-baseline gap-x-5 gap-y-1 border-b py-3">
            <strong className="min-w-0 font-bold">{e.customer_name}</strong>
            <span className="min-w-0 flex-1 basis-60 text-soft">
              {[e.service_name, e.staff_name, `${formatDate(e.date, 'full')}, ${wholeDay(e) ? t('waitlist.parts.all') : `${e.from_time}–${e.to_time}`}`].filter(Boolean).join(', ')}
            </span>
            {e.status === 'offered' && <Status plain tone="open">{t('waitlist.status.offered')}</Status>}
          </li>
        ))}
      </ul>
      <Pagination meta={data.pagination} onPage={setPage} />
    </Section>
  );
}
