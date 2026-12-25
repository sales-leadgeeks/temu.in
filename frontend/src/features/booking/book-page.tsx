import { type ComponentProps, lazy, type ReactNode, type RefObject, Suspense, useEffect, useRef, useState } from 'react';
import { Trans, useTranslation } from 'react-i18next';
import { Link, useNavigate, useParams, useSearchParams } from 'react-router';
import { z } from 'zod';
import { api, type Schemas } from '@/api/client';
import { ApiError, errorCode } from '@/api/errors';
import { NotFoundPage } from '@/app/status-pages';
import { Nota, NotaLine, NotaLines } from '@/components/nota';
import { Button } from '@/components/ui/button';
import { Alert, EmptyState, LoadError, Loading, PageLoading, useErrorText } from '@/components/ui/feedback';
import { Field, Input, Textarea } from '@/components/ui/form';
import { PageHeader } from '@/components/ui/layout';
import { VerifyNotice } from '@/features/auth/verify-notice';
import { cn } from '@/lib/cn';
import { useDuration } from '@/lib/duration';
import { optionalPhone, optionalText, requiredText, useFieldError, useZodForm } from '@/lib/forms';
import { addDays, formatDate, formatDeadline, rupiah, today } from '@/lib/format';
import { usePageMeta } from '@/lib/page';
import { refreshPaths } from '@/lib/query';
import { useSession } from '@/lib/session';
import { clearDraft, keyFor, loadDraft, saveDraft } from './draft';
import { openPayment } from './payment';
import { PriceLines } from './price-lines';
import { type Applied, PromoInput } from './promo';
import { parseRepeat, RepeatPicker, SeriesError, usePreview } from './series';
import { ServiceChoice } from './service-choice';
import { availabilityPath, useLiveAvailability } from './use-live-availability';

// The calendar is not needed for the first question and must not hold it up, but
// it is on its way from the start.
const timeStep = import('./time-step');
timeStep.catch(() => undefined); // reported when it is needed
const TimeStep = lazy(() => timeStep);

/** The slot is gone or no longer allowed: the customer has to choose another time. */
const chooseAgain = new Set(['staff_not_found', 'slot_taken', 'slot_not_offered', 'slot_too_soon', 'slot_too_far', 'slot_in_past', 'invalid_slot']);

/** The open step. What came before it stands on the nota. */
function Step({ n, title, read, children }: { n: number; title: string; /** What this step asks to read first, when that is not its own heading. */ read?: RefObject<HTMLElement | null>; children: ReactNode }) {
  const { t } = useTranslation();
  const heading = useRef<HTMLHeadingElement>(null);
  const shown = useRef(n);
  // The question somebody arrives at is simply there; the next ones come in its place.
  const [first] = useState(n);
  useEffect(() => {
    // Follow the customer to the step that just opened.
    if (shown.current !== n) {
      heading.current?.focus({ preventScroll: true });
      const target = read?.current ?? heading.current;
      const top = target?.getBoundingClientRect().top ?? 0;
      // Stays where it is when the question can be seen: below the header, in the upper half.
      if (top < 64 || top > window.innerHeight / 2) target?.scrollIntoView?.({ behavior: window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth', block: 'start' });
    }
    shown.current = n;
  }, [n, read]);
  return (
    <section aria-current="step">
      <div className="mb-5 flex items-end justify-between gap-6 border-b-2 border-print pb-2.5">
        <h2 ref={heading} tabIndex={-1} className="type-heading scroll-mt-24 outline-none">
          {title}
        </h2>
        <p className="shrink-0 type-small text-soft">{t('booking.stepOf', { n })}</p>
      </div>
      <div key={n} className={cn(n !== first && 'arrives')}>
        {children}
      </div>
    </section>
  );
}

export function BookPage() {
  const { slug = '' } = useParams();
  const { data, error, isPending, refetch } = api.useQuery('get', '/api/providers/{providerId}', { params: { path: { providerId: slug } } });
  if (isPending) return <PageLoading />;
  if ((error as unknown) instanceof ApiError && (error as unknown as ApiError).status === 404) return <NotFoundPage />;
  if (error) {
    return (
      <main className="sheet pt-10">
        <LoadError error={error} retry={() => void refetch()} />
      </main>
    );
  }
  return <BookingSteps provider={data.provider} />;
}

const detailsSchema = z.object({ name: requiredText(), phone: optionalPhone, notes: optionalText(1000) });
type Details = z.output<typeof detailsSchema>;

function BookingSteps({ provider }: { provider: Schemas['ProviderPage'] }) {
  const { t } = useTranslation();
  const duration = useDuration();
  const navigate = useNavigate();
  const errorText = useErrorText();
  usePageMeta({ title: t('booking.title', { name: provider.business_name }) });
  const { status, account } = useSession();
  const [params, setParams] = useSearchParams();
  const [draft, setDraft] = useState(() => loadDraft(provider.id));
  const [details, setDetails] = useState<Details | null>(() => (draft.done ? { name: draft.name, phone: draft.phone, notes: draft.notes } : null));
  const [editing, setEditing] = useState<1 | 2 | 3 | null>(null);
  const [lostSlot, setLostSlot] = useState<unknown>(null);
  const [skipped, setSkipped] = useState<Set<string>>(new Set());
  const [promo, setPromo] = useState<Applied | null>(null);
  const form = useRef<HTMLDivElement>(null);

  // Service, date and time live in the address: signing in, reloading and
  // sharing the link keep them.
  const service = provider.services.find((s) => s.id === params.get('service')) ?? (provider.services.length === 1 ? provider.services[0] : undefined);
  // Only people who do the service; with one of them there is nothing to choose.
  const people = provider.staff.filter((p) => service && p.service_ids.includes(service.id));
  const person = people.find((p) => p.id === params.get('with'));
  // The chosen person has left or stopped doing this. Nobody else takes over
  // without the customer choosing a time again.
  const personGone = Boolean(service && params.get('with')) && !person;
  const date = /^\d{4}-\d{2}-\d{2}$/.test(params.get('date') ?? '') ? params.get('date')! : undefined;
  const [start, end] = (params.get('time') ?? '').split('-');
  const slot = !personGone && date && /^\d{2}:\d{2}$/.test(start) && /^\d{2}:\d{2}$/.test(end ?? '') ? { date, start_time: start, end_time: end } : undefined;
  const set = (changes: Record<string, string | undefined>) =>
    setParams(
      (previous) => {
        const next = new URLSearchParams(previous);
        for (const [k, v] of Object.entries(changes)) {
          if (v) next.set(k, v);
          else next.delete(k);
        }
        return next;
      },
      { replace: true, preventScrollReset: true }
    );

  const repeat = provider.rules.allow_series ? parseRepeat(params.get('repeat')) : null;

  const step = editing ?? (!service ? 1 : !slot ? 2 : !details ? 3 : 4);
  const here = `/p/${provider.slug}/book?${params}`;

  const create = api.useMutation('post', '/api/bookings', {
    onSuccess: ({ booking }) => {
      clearDraft(provider.id);
      void refreshPaths('/api/bookings', '/api/providers', '/api/notifications');
      if (booking.payment?.redirect_url) openPayment(booking.payment.redirect_url);
      else void navigate(`/bookings/${booking.id}`, { replace: true, state: { created: true } });
    },
    onError: (error: unknown) => {
      if (errorCode(error) === 'series_conflict') void refreshPaths('/api/bookings/series/preview');
      if (!chooseAgain.has(errorCode(error))) return;
      setLostSlot(error);
      set({ time: undefined });
      setEditing(null);
      void refreshPaths(availabilityPath);
    }
  });

  if (provider.services.length === 0) {
    return (
      <main className="sheet pt-10">
        <EmptyState title={t('discovery.noServices')} />
      </main>
    );
  }

  const submit = (dates: string[]) => {
    if (!service || !slot || !details) return;
    const body = { provider_id: provider.id, service_id: service.id, staff_id: person?.id, customer_name: details.name, phone: details.phone || undefined, notes: details.notes, slot, repeat: repeat && dates.length > 0 ? { every_weeks: repeat.every, dates } : undefined, promo_code: promo?.code };
    const next = keyFor(draft, JSON.stringify(body));
    setDraft(next);
    saveDraft(provider.id, next);
    create.mutate({ body, headers: { 'Idempotency-Key': next.key } });
  };

  // Once the request is on its way, the time is taken by this very booking.
  const watching = create.isIdle || chooseAgain.has(errorCode(create.error));
  const cutoff = provider.rules.cancellation_cutoff_hours;
  const starts = slot && new Date(`${slot.date}T${slot.start_time}:00${{ WIB: '+07:00', WITA: '+08:00', WIT: '+09:00' }[provider.timezone_label]}`);
  const deadline = starts && new Date(starts.getTime() - cutoff * 3_600_000);
  // Paying for something that can no longer be cancelled with a refund or moved.
  const tooLate = Boolean(service?.price && deadline && deadline <= new Date());
  const change = (to: 1 | 2 | 3, title: string) =>
    to < step && (
      <button type="button" onClick={() => setEditing(to)} aria-label={t('booking.changeStep', { step: title })} className="link -my-1 min-h-9 shrink-0 type-small">
        {t('booking.change')}
      </button>
    );
  // On a phone the nota waits until there is something to check. Until then the
  // answers so far are a line each, so that the next question is on the screen.
  const empty = 'max-lg:hidden';
  const asking = step === 2 || step === 3;
  const price = service && (service.price ? rupiah(service.price) : t('common.free'));
  return (
    <main className="sheet pt-8 sm:pt-12">
      <PageHeader title={t('booking.heading')} back={{ to: `/p/${provider.slug}`, label: provider.business_name }} />
      <div className="grid items-start gap-x-16 gap-y-8 lg:grid-cols-[23rem_1fr]">
        {asking && service && (
          <ul className="border-t-2 border-print lg:hidden">
            <li className="flex items-baseline justify-between gap-4 border-b py-2.5">
              <span className="font-medium text-pen">{[service.name, price].join(', ')}</span>
              {provider.services.length > 1 && change(1, t('booking.stepService'))}
            </li>
            {step === 3 && slot && (
              <li className="flex items-baseline justify-between gap-4 border-b py-2.5">
                <span className="font-medium text-pen">{`${formatDate(slot.date, 'short')}, ${slot.start_time}–${slot.end_time} ${provider.timezone_label}`}</span>
                {change(2, t('booking.stepTime'))}
              </li>
            )}
          </ul>
        )}
        <div ref={form} className={cn('scroll-mt-24 lg:sticky lg:top-24', (!service || asking) && empty)}>
          <Nota title={provider.business_name} travels="nota">
            <NotaLines>
              <NotaLine
                label={t('booking.service')}
                value={service?.name}
                note={service && duration(service.duration)}
                action={provider.services.length > 1 && change(1, t('booking.stepService'))}
                className={cn(!service && empty)}
              />
              <NotaLine
                label={t('booking.time')}
                value={slot && `${formatDate(slot.date, 'short')}\n${slot.start_time}–${slot.end_time} ${provider.timezone_label}`}
                note={slot && people.length > 1 && (person?.name ? t('booking.withName', { name: person.name }) : t('booking.withAnyone'))}
                action={slot && change(2, t('booking.stepTime'))}
                className={cn(!slot && empty)}
              />
              <NotaLine
                label={t('booking.forName')}
                value={details?.name ?? ''}
                note={details?.phone}
                action={details && change(3, t('booking.stepDetails'))}
                className={cn(!details && empty)}
              />
              {details?.notes && <NotaLine label={t('booking.notes')} value={details.notes} />}
              <PriceLines price={service && (promo?.price ?? service.price)} discount={promo?.discount} code={promo?.code} className={cn(!service && empty)} />
            </NotaLines>
          </Nota>
        </div>

        <div className="grid gap-6">
          {service && slot && step > 2 && watching && (
            <SlotWatch
              key={`${slot.date} ${slot.start_time} ${person?.id}`}
              providerId={provider.id}
              query={{ service_id: service.id, staff_id: person?.id, date: slot.date }}
              start={slot.start_time}
              onChooseAgain={() => {
                set({ time: undefined });
                setEditing(null);
              }}
            />
          )}

          <Step n={step} read={step === 4 ? form : undefined} title={[t('booking.stepService'), t('booking.stepTime'), t('booking.stepDetails'), t('booking.stepConfirm')][step - 1]}>
            {step === 1 && (
              <ServiceChoice
                services={provider.services}
                value={service?.id}
                onChoose={(id) => {
                  setPromo(null);
                  set({ service: id, ...(id !== service?.id && { time: undefined, with: undefined }) });
                  setEditing(null);
                }}
              />
            )}

            {step === 2 && service && (
              <>
                {lostSlot !== null && (
                  <Alert tone="warning" className="mb-6" title={t('booking.lostTitle')}>
                    {errorText(lostSlot)}
                  </Alert>
                )}
                {personGone && (
                  <Alert tone="warning" className="mb-6" title={t('booking.personGoneTitle')}>
                    {t('booking.personGoneBody', { name: provider.business_name })}
                  </Alert>
                )}
                <Suspense fallback={<Loading rows={6} className="h-14" />}>
                  <TimeStep
                    people={people}
                    personId={person?.id}
                    onPerson={(id) => set({ with: id, time: undefined })}
                    picker={{
                      providerId: provider.id,
                      purpose: { serviceId: service.id, staffId: person?.id },
                      timezone: provider.timezone,
                      timezoneLabel: provider.timezone_label,
                      maxAdvanceDays: provider.rules.max_advance_days,
                      date,
                      slot,
                      onDate: (d) => set({ date: d, time: undefined }),
                      onSlot: (s) => {
                        setLostSlot(null);
                        set({ date: s.date, time: `${s.start_time}-${s.end_time}`, with: person?.id });
                        setEditing(null);
                      }
                    }}
                    waitlist={{
                      provider,
                      serviceId: service.id,
                      person,
                      date,
                      first: today(provider.timezone),
                      last: addDays(today(provider.timezone), provider.rules.max_advance_days),
                      here,
                      onFree: (d) => set({ date: d, time: undefined })
                    }}
                  />
                </Suspense>
              </>
            )}

            {step === 3 && (
              <DetailsForm
                initial={details ?? { name: draft.name || account?.name || '', phone: draft.phone || account?.phone || '', notes: draft.notes }}
                onChange={(values) => {
                  const next = { ...draft, ...values };
                  setDraft(next);
                  saveDraft(provider.id, next);
                }}
                onDone={(values) => {
                  const next = { ...draft, ...values, done: true };
                  setDraft(next);
                  saveDraft(provider.id, next);
                  setDetails(values);
                  setEditing(null);
                }}
              />
            )}

            {step === 4 && service && slot && details && (
              <div className="grid gap-7">
                <div>
                  <h3 className="type-name">{t('booking.policyTitle')}</h3>
                  <ul className="measure mt-2 grid gap-2">
                    {[service.price > 0 && t('booking.policyHold'), !tooLate && cancellationText(), !tooLate && t('booking.policyMove')].filter(Boolean).map((rule) => (
                      <li key={String(rule)} className="border-t pt-2">
                        {rule}
                      </li>
                    ))}
                    <li className="border-t pt-2 text-soft">
                      <Trans i18nKey="booking.policyLink" components={{ refunds: <Link to="/refunds" className="link" /> }} />
                    </li>
                  </ul>
                </div>
                {/* The one rule that costs money stands where the money is spent. */}
                {tooLate && <Alert tone="warning">{cancellationText()}</Alert>}
                {status === 'guest' ? (
                  <Alert
                    title={t('booking.signInTitle')}
                    action={
                      <div className="flex flex-wrap items-center gap-x-6 gap-y-2">
                        <Button asChild size="lg">
                          <Link to={`/login?next=${encodeURIComponent(here)}`}>{t('nav.signIn')}</Link>
                        </Button>
                        <Link to={`/register?next=${encodeURIComponent(here)}`} className="link py-2">
                          {t('nav.register')}
                        </Link>
                      </div>
                    }
                  >
                    {t('booking.signInBody')}
                  </Alert>
                ) : account && !account.is_verified ? (
                  <VerifyNotice reason={t('auth.verify.reasonBooking')} />
                ) : (
                  <Confirm
                    provider={provider}
                    service={service}
                    staffId={person?.id}
                    slot={slot}
                    repeat={repeat}
                    onRepeat={(raw) => {
                      setSkipped(new Set());
                      set({ repeat: raw });
                    }}
                    skipped={skipped}
                    onSkip={setSkipped}
                    promo={promo}
                    onPromo={setPromo}
                    error={chooseAgain.has(errorCode(create.error)) ? null : create.error}
                    busy={create.isPending || create.isSuccess}
                    onSubmit={submit}
                  />
                )}
              </div>
            )}
          </Step>
        </div>
      </div>
    </main>
  );

  function cancellationText() {
    if (!deadline || !service) return '';
    if (!service.price) return cutoff ? t('booking.policyCancelFree') : t('discovery.cancellationAlways');
    if (tooLate) return t('booking.policyCancelLate');
    return t('booking.policyCancel', { deadline: `${formatDeadline(deadline.toISOString(), provider.timezone)} ${provider.timezone_label}` });
  }
}

type ConfirmProps = Omit<ComponentProps<typeof RepeatPicker>, 'preview' | 'due'> & { promo: Applied | null; onPromo: (promo: Applied | null) => void; error: unknown; busy: boolean; onSubmit: (dates: string[]) => void };

function Confirm({ error, busy, onSubmit, promo, onPromo, ...choice }: ConfirmProps) {
  const { t } = useTranslation();
  const preview = usePreview(choice);
  const { service, repeat, skipped, provider } = choice;
  const price = promo?.price ?? service.price;
  const dates = repeat ? (preview.data?.occurrences.slice(1).filter((o) => o.available && !skipped.has(o.date)).map((o) => o.date) ?? []) : [];
  return (
    <>
      {provider.rules.allow_series && <RepeatPicker {...choice} due={price} preview={preview} />}
      {service.price > 0 && <PromoInput providerId={provider.id} serviceId={service.id} applied={promo} onApply={onPromo} />}
      <SeriesError error={error} />
      <Button size="lg" className="sm:justify-self-start" busy={busy} disabled={repeat !== null && !preview.data} onClick={() => onSubmit(dates)}>
        {price ? t('booking.pay', { price: rupiah(price) }) : dates.length ? t('series.confirm', { count: dates.length + 1 }) : t('booking.confirm')}
      </Button>
    </>
  );
}

/** Says so as soon as somebody else takes the chosen time, not only when the customer confirms. */
function SlotWatch({ providerId, query, start, onChooseAgain }: { providerId: string; query: { service_id: string; staff_id?: string; date: string }; start: string; onChooseAgain: () => void }) {
  const { t } = useTranslation();
  const live = useLiveAvailability(providerId);
  const { data, isFetchedAfterMount } = api.useQuery(
    'get',
    '/api/providers/{providerId}/availability',
    { params: { path: { providerId }, query } },
    { refetchOnMount: 'always', refetchInterval: live ? 300_000 : 30_000 }
  );
  if (!data || !isFetchedAfterMount || data.slots.some((s) => s.start_time === start)) return null;
  return (
    <Alert
      tone="warning"
      title={t('booking.goneTitle')}
      action={
        <Button size="sm" onClick={onChooseAgain}>
          {t('booking.goneAction')}
        </Button>
      }
    />
  );
}

function DetailsForm({ initial, onChange, onDone }: { initial: Details; onChange: (values: Partial<Details>) => void; onDone: (values: Details) => void }) {
  const { t } = useTranslation();
  const form = useZodForm(detailsSchema, initial);
  const fieldError = useFieldError();
  const { errors } = form.formState;
  const remember = { onBlur: () => onChange(form.getValues()) };
  return (
    <form noValidate className="grid max-w-xl gap-6" onSubmit={form.handleSubmit(onDone)}>
      <Field label={t('booking.name')} hint={t('booking.nameHint')} error={fieldError(errors.name)}>
        {(p) => <Input {...p} autoComplete="name" {...form.register('name', remember)} />}
      </Field>
      <Field label={t('booking.phone')} optional hint={t('booking.phoneHint')} error={fieldError(errors.phone)}>
        {(p) => <Input {...p} type="tel" autoComplete="tel" {...form.register('phone', remember)} />}
      </Field>
      <Field label={t('booking.notes')} optional hint={t('booking.notesHint')} error={fieldError(errors.notes)}>
        {(p) => <Textarea {...p} maxLength={1000} {...form.register('notes', remember)} />}
      </Field>
      <Button type="submit" size="lg" className="sm:justify-self-start">
        {t('booking.next')}
      </Button>
    </form>
  );
}
