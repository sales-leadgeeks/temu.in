import { type ComponentProps, type ReactNode, useEffect, useRef, useState } from 'react';
import { Trans, useTranslation } from 'react-i18next';
import { Link, useNavigate, useParams, useSearchParams } from 'react-router';
import { z } from 'zod';
import { api, type Schemas } from '@/api/client';
import { ApiError, errorCode } from '@/api/errors';
import { NotFoundPage } from '@/app/status-pages';
import { CalendarLeaf } from '@/components/calendar-leaf';
import { Button } from '@/components/ui/button';
import { Alert, EmptyState, LoadError, PageLoading, useErrorText } from '@/components/ui/feedback';
import { Field, Input, Textarea } from '@/components/ui/form';
import { Card, Facts, PageHeader } from '@/components/ui/layout';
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
import { type Applied, PromoInput } from './promo';
import { parseRepeat, RepeatPicker, SeriesError, usePreview } from './series';
import { SlotPicker } from './slot-picker';
import { availabilityPath, useLiveAvailability } from './use-live-availability';
import { JoinWaitlist } from './waitlist';

/** The slot is gone or no longer allowed: the customer has to choose another time. */
const chooseAgain = new Set(['staff_not_found', 'slot_taken', 'slot_not_offered', 'slot_too_soon', 'slot_too_far', 'slot_in_past', 'invalid_slot']);

function Step({ n, title, summary, active, done, onEdit, children }: { n: number; title: string; summary?: ReactNode; active: boolean; done: boolean; onEdit?: () => void; children: ReactNode }) {
  const { t } = useTranslation();
  const heading = useRef<HTMLHeadingElement>(null);
  const wasActive = useRef(active);
  useEffect(() => {
    // Follow the customer to the step that just opened.
    if (active && !wasActive.current) {
      heading.current?.focus({ preventScroll: true });
      heading.current?.scrollIntoView?.({ behavior: 'smooth', block: 'start' });
    }
    wasActive.current = active;
  }, [active]);
  return (
    <Card aria-current={active ? 'step' : undefined} className={cn('scroll-mt-20', !active && !done && 'opacity-60')}>
      <div className="flex items-start gap-4">
        <span aria-hidden className={cn('font-numeral text-3xl leading-none', active || done ? 'text-brand' : 'text-ink-soft')}>
          {n}
        </span>
        <div className="min-w-0 flex-1">
          <h2 ref={heading} tabIndex={-1} className="scroll-mt-24 text-xl leading-tight font-bold outline-none">
            {title}
          </h2>
          {!active && summary && <div className="mt-1 text-ink-soft">{summary}</div>}
        </div>
        {!active && done && onEdit && (
          <Button variant="quiet" size="sm" onClick={onEdit} aria-label={t('booking.changeStep', { step: title })}>
            {t('booking.change')}
          </Button>
        )}
      </div>
      {active && <div className="mt-5">{children}</div>}
    </Card>
  );
}

export function BookPage() {
  const { slug = '' } = useParams();
  const { data, error, isPending, refetch } = api.useQuery('get', '/api/providers/{providerId}', { params: { path: { providerId: slug } } });
  if (isPending) return <PageLoading />;
  if ((error as unknown) instanceof ApiError && (error as unknown as ApiError).status === 404) return <NotFoundPage />;
  if (error) {
    return (
      <main className="mx-auto max-w-3xl px-4 py-10">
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
      <main className="mx-auto max-w-3xl px-4 py-10">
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
  return (
    <main className="mx-auto max-w-3xl px-4 py-8">
      <PageHeader title={t('booking.heading')} back={{ to: `/p/${provider.slug}`, label: provider.business_name }} />
      <div className="grid gap-4">
        <Step
          n={1}
          title={t('booking.stepService')}
          active={step === 1}
          done={Boolean(service)}
          onEdit={provider.services.length > 1 ? () => setEditing(1) : undefined}
          summary={service && `${service.name} · ${duration(service.duration)} · ${service.price ? rupiah(service.price) : t('common.free')}`}
        >
          <ul className="grid gap-2">
            {provider.services.map((s) => (
              <li key={s.id}>
                <button
                  type="button"
                  aria-pressed={s.id === service?.id}
                  onClick={() => {
                    setPromo(null);
                    set({ service: s.id, ...(s.id !== service?.id && { time: undefined, with: undefined }) });
                    setEditing(null);
                  }}
                  className="grid w-full gap-x-4 rounded-xl border border-line-strong p-4 text-left hover:border-brand hover:bg-brand-soft aria-pressed:border-brand sm:grid-cols-[1fr_auto]"
                >
                  <span className="font-bold">{s.name}</span>
                  <span className="font-semibold sm:text-right">{s.price ? rupiah(s.price) : t('common.free')}</span>
                  <span className="text-sm text-ink-soft">
                    {duration(s.duration)}
                    {s.description && ` · ${s.description}`}
                  </span>
                </button>
              </li>
            ))}
          </ul>
        </Step>

        <Step
          n={2}
          title={t('booking.stepTime')}
          active={step === 2}
          done={Boolean(slot)}
          onEdit={() => setEditing(2)}
          summary={slot && [`${formatDate(slot.date, 'full')}, ${slot.start_time}–${slot.end_time} ${provider.timezone_label}`, person?.name].filter(Boolean).join(' · ')}
        >
          {lostSlot !== null && (
            <Alert tone="warning" className="mb-4" title={t('booking.lostTitle')}>
              {errorText(lostSlot)}
            </Alert>
          )}
          {personGone && (
            <Alert tone="warning" className="mb-4" title={t('booking.personGoneTitle')}>
              {t('booking.personGoneBody', { name: provider.business_name })}
            </Alert>
          )}
          {people.length > 1 && <PersonPicker people={people} value={person?.id ?? ''} onChange={(id) => set({ with: id, time: undefined })} />}
          {service && (
            <SlotPicker
              key={`${service.id} ${person?.id}`}
              providerId={provider.id}
              purpose={{ serviceId: service.id, staffId: person?.id }}
              timezone={provider.timezone}
              timezoneLabel={provider.timezone_label}
              maxAdvanceDays={provider.rules.max_advance_days}
              date={date}
              slot={slot}
              onDate={(d) => set({ date: d, time: undefined })}
              onSlot={(s) => {
                setLostSlot(null);
                set({ date: s.date, time: `${s.start_time}-${s.end_time}`, with: person?.id });
                setEditing(null);
              }}
            />
          )}
          {service && (
            <JoinWaitlist
              provider={provider}
              serviceId={service.id}
              person={person}
              date={date}
              first={today(provider.timezone)}
              last={addDays(today(provider.timezone), provider.rules.max_advance_days)}
              here={here}
              onFree={(d) => set({ date: d, time: undefined })}
            />
          )}
        </Step>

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

        <Step
          n={3}
          title={t('booking.stepDetails')}
          active={step === 3}
          done={Boolean(details)}
          onEdit={() => setEditing(3)}
          summary={details && [details.name, details.phone, details.notes].filter(Boolean).join(' · ')}
        >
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
        </Step>

        <Step n={4} title={t('booking.stepConfirm')} active={step === 4} done={false}>
          {service && slot && details && (
            <div className="grid gap-5">
              <div className="flex gap-4">
                <CalendarLeaf date={slot.date} />
                <Facts
                  className="content-start"
                  items={[
                    [t('booking.service'), service.name],
                    [t('booking.with'), people.length > 1 && (person?.name ?? t('booking.anyone'))],
                    [t('booking.time'), `${slot.start_time}–${slot.end_time} ${provider.timezone_label}`],
                    [t('booking.place'), [provider.business_name, provider.address, provider.city].filter(Boolean).join(', ')],
                    [t('promo.discount'), promo && `${promo.code}, ${rupiah(-promo.discount)}`],
                    [t('booking.total'), <strong key="price">{service.price ? rupiah(promo?.price ?? service.price) : t('common.free')}</strong>]
                  ]}
                />
              </div>
              <div className="rounded-xl bg-sunken p-4 text-[0.95rem]">
                <h3 className="font-bold">{t('booking.policyTitle')}</h3>
                <ul className="mt-1 list-disc pl-5">
                  {service.price > 0 && <li>{t('booking.policyHold')}</li>}
                  <li>{cancellationText()}</li>
                  <li>{t('booking.policyMove')}</li>
                </ul>
                <p className="mt-2">
                  <Trans i18nKey="booking.policyLink" components={{ refunds: <Link to="/refunds" className="font-semibold text-brand hover:underline" /> }} />
                </p>
              </div>
              {status === 'guest' ? (
                <div className="grid gap-3">
                  <Alert title={t('booking.signInTitle')}>{t('booking.signInBody')}</Alert>
                  <div className="flex flex-wrap gap-2">
                    <Button asChild size="lg">
                      <Link to={`/login?next=${encodeURIComponent(here)}`}>{t('nav.signIn')}</Link>
                    </Button>
                    <Button asChild size="lg" variant="secondary">
                      <Link to={`/register?next=${encodeURIComponent(here)}`}>{t('nav.register')}</Link>
                    </Button>
                  </div>
                </div>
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
    </main>
  );

  function cancellationText() {
    if (!slot || !service) return '';
    if (!service.price) return cutoff ? t('booking.policyCancelFree') : t('discovery.cancellationAlways');
    const starts = new Date(`${slot.date}T${slot.start_time}:00${{ WIB: '+07:00', WITA: '+08:00', WIT: '+09:00' }[provider.timezone_label]}`);
    const deadline = new Date(starts.getTime() - cutoff * 3_600_000);
    if (deadline <= new Date()) return t('booking.policyCancelLate');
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
      <Button size="lg" busy={busy} disabled={repeat !== null && !preview.data} onClick={() => onSubmit(dates)}>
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

function PersonPicker({ people, value, onChange }: { people: Schemas['StaffPerson'][]; value: string; onChange: (id: string) => void }) {
  const { t } = useTranslation();
  return (
    <fieldset className="mb-6">
      <legend className="mb-2 font-bold">{t('booking.stepPerson')}</legend>
      <div className="flex flex-wrap gap-2">
        {[{ id: '', name: t('booking.anyone') }, ...people].map((p) => (
          <label
            key={p.id}
            className="grid min-h-11 cursor-pointer content-center rounded-lg border border-line-strong bg-surface px-4 py-1.5 font-semibold hover:border-brand has-checked:border-brand has-checked:bg-brand has-checked:text-on-brand has-focus-visible:outline-3 has-focus-visible:outline-offset-2 has-focus-visible:outline-brand"
          >
            <input type="radio" name="person" className="sr-only" checked={value === p.id} onChange={() => onChange(p.id)} />
            {p.name}
          </label>
        ))}
      </div>
      {!value && <p className="mt-2 text-sm text-ink-soft">{t('booking.anyoneHint')}</p>}
    </fieldset>
  );
}

function DetailsForm({ initial, onChange, onDone }: { initial: Details; onChange: (values: Partial<Details>) => void; onDone: (values: Details) => void }) {
  const { t } = useTranslation();
  const form = useZodForm(detailsSchema, initial);
  const fieldError = useFieldError();
  const { errors } = form.formState;
  const remember = { onBlur: () => onChange(form.getValues()) };
  return (
    <form noValidate className="grid gap-4" onSubmit={form.handleSubmit(onDone)}>
      <Field label={t('booking.name')} hint={t('booking.nameHint')} error={fieldError(errors.name)}>
        {(p) => <Input {...p} autoComplete="name" {...form.register('name', remember)} />}
      </Field>
      <Field label={t('booking.phone')} optional hint={t('booking.phoneHint')} error={fieldError(errors.phone)}>
        {(p) => <Input {...p} type="tel" autoComplete="tel" {...form.register('phone', remember)} />}
      </Field>
      <Field label={t('booking.notes')} optional hint={t('booking.notesHint')} error={fieldError(errors.notes)}>
        {(p) => <Textarea {...p} maxLength={1000} {...form.register('notes', remember)} />}
      </Field>
      <Button type="submit" size="lg">
        {t('booking.next')}
      </Button>
    </form>
  );
}
