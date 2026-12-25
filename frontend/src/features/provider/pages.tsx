import { CalendarPlus, Download, Pencil, Plus, Trash2 } from 'lucide-react';
import { useMutation } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useParams, useSearchParams } from 'react-router';
import { toast } from 'sonner';
import { z } from 'zod';
import { api, download, type Schemas } from '@/api/client';
import { ApiError } from '@/api/errors';
import { NotFoundPage } from '@/app/status-pages';
import { CalendarLeaf } from '@/components/calendar-leaf';
import { Button } from '@/components/ui/button';
import { ConfirmDialog, Dialog } from '@/components/ui/dialog';
import { Alert, EmptyState, ErrorAlert, Loading, LoadError, PageLoading } from '@/components/ui/feedback';
import { Checkbox, Field, Input, Select, SwitchRow, Textarea, TimeSelect } from '@/components/ui/form';
import { Badge, Card, DataTable, Facts, PageHeader, Pagination } from '@/components/ui/layout';
import { BookingBadge, PaymentBadge } from '@/features/booking/status';
import { ReviewList } from '@/features/review/review-list';
import { useDuration } from '@/lib/duration';
import { formText } from '@/lib/form-text';
import { applyServerErrors, optionalText, requiredText, useFieldError, useZodForm } from '@/lib/forms';
import { addDays, count, decimal, formatDate, formatInstant, rupiah, today } from '@/lib/format';
import { currentLanguage } from '@/lib/i18n';
import { usePageMeta } from '@/lib/page';
import { refreshPaths } from '@/lib/query';
import { WidgetCard } from './widget-card';
import { HoursEditor } from './hours-editor';
import { ManualBookingDialog } from './manual-booking';
import { Photos } from './photos';
import { ProfileForm } from './profile-form';
import { ProviderWaitlist } from '@/features/booking/waitlist';
import { useProvider } from './shared';
import { useTeam } from './use-team';

type Booking = Schemas['ProviderBooking'];

function BookingRow({ booking }: { booking: Booking }) {
  return (
    <li className="relative grid grid-cols-[4.5rem_1fr] gap-x-3 gap-y-1 rounded-xl border bg-surface p-3 hover:shadow-sheet sm:grid-cols-[6rem_1fr_auto] sm:items-center sm:p-4">
      <p className="font-bold tabular-nums">
        {booking.start_time}
        <span className="block text-sm font-normal text-ink-soft">{booking.end_time}</span>
      </p>
      <div className="min-w-0">
        <h3 className="font-bold">
          <Link to={`/dashboard/bookings/${booking.id}`} className="after:absolute after:inset-0">
            {booking.customer_name || '–'}
          </Link>
        </h3>
        <p className="text-ink-soft">{[booking.service_name, booking.staff_name].filter(Boolean).join(' · ')}</p>
      </div>
      <div className="col-start-2 sm:col-start-3">
        <BookingBadge status={booking.status} offer={booking.is_offer} />
      </div>
    </li>
  );
}

function SetupList() {
  const { t } = useTranslation();
  const provider = useProvider();
  const path = { providerId: provider.id };
  const services = api.useQuery('get', '/api/providers/{providerId}/services', { params: { path, query: { limit: 1 } } });
  const { people } = useTeam();
  const hours = api.useQuery('get', '/api/providers/{providerId}/staff/{staffId}/hours', { params: { path: { ...path, staffId: people[0]?.id ?? '' } } }, { enabled: people.length > 0 });
  if (!services.data || !hours.data) return null;
  const steps: [string, string, boolean][] = [
    // Businesses from before cities existed have none.
    ...(provider.city && provider.phone ? [] : [['/dashboard/profile#city', t('provider.setupProfile'), false] as [string, string, boolean]]),
    ['/dashboard/services', t('provider.setupServices'), services.data.pagination.total > 0],
    ['/dashboard/hours', t('provider.setupHours'), hours.data.hours.length > 0],
    ['/dashboard/profile', t('provider.setupPhotos'), provider.photos.length > 0]
  ];
  if (steps.every(([, , done]) => done)) return null;
  return (
    <Card className="mb-6">
      <h2 className="mb-3 text-lg font-bold">{t('provider.setupTitle')}</h2>
      <ul className="grid gap-2">
        {steps.map(([to, label, done]) => (
          <li key={to} className="flex items-center gap-3">
            <Badge tone={done ? 'good' : 'wait'}>{done ? t('provider.setupDone') : t('provider.setupOpen')}</Badge>
            {done ? (
              <span className="text-ink-soft">{label}</span>
            ) : (
              <Link to={to} className="font-semibold text-brand hover:underline">
                {label}
              </Link>
            )}
          </li>
        ))}
      </ul>
    </Card>
  );
}

export function TodayPage() {
  const { t } = useTranslation();
  const provider = useProvider();
  usePageMeta({ title: t('provider.nav.today') });
  const [open, setOpen] = useState(false);
  const now = today(provider.timezone);
  const path = { providerId: provider.id };
  const week = api.useQuery('get', '/api/providers/{providerId}/bookings', { params: { path, query: { from: now, to: addDays(now, 6), limit: 100 } } }, { refetchInterval: 60_000 });
  const month = api.useQuery('get', '/api/providers/{providerId}/analytics', { params: { path, query: { from: `${now.slice(0, 8)}01`, to: now } } });
  const shown = week.data?.bookings.filter((b) => b.status !== 'expired' && b.status !== 'cancelled') ?? [];
  const days = [...new Set([now, ...shown.map((b) => b.booking_date)])];
  return (
    <>
      <PageHeader
        title={provider.business_name}
        action={
          <Button onClick={() => setOpen(true)}>
            <CalendarPlus aria-hidden />
            {t('provider.manualAction')}
          </Button>
        }
      >
        {provider.status === 'approved' && provider.is_active && (
          <Link to={`/p/${provider.slug}`} className="font-semibold text-brand hover:underline">
            {t('provider.publicPage')}
          </Link>
        )}
      </PageHeader>
      <SetupList />
      {month.data && (
        <dl className="mb-8 grid grid-cols-2 gap-3 sm:grid-cols-3">
          {[
            [t('provider.bookingsMonth'), count(month.data.analytics.totals.bookings)],
            [t('provider.revenueMonth'), rupiah(month.data.analytics.totals.online_revenue)],
            [t('provider.rating'), provider.rating_count ? `${decimal(provider.rating_avg)} (${count(provider.rating_count)})` : '–']
          ].map(([label, value]) => (
            <div key={label} className="rounded-2xl border bg-surface p-4">
              <dt className="text-sm text-ink-soft">{label}</dt>
              <dd className="mt-1 text-[clamp(1rem,4.6vw,1.25rem)] font-extrabold tabular-nums">{value}</dd>
            </div>
          ))}
        </dl>
      )}
      {week.isPending && <Loading className="h-20" />}
      {week.error && <LoadError error={week.error} retry={() => void week.refetch()} />}
      {week.data && (
        <div className="grid gap-8">
          {days.map((day) => {
            const bookings = shown.filter((b) => b.booking_date === day);
            return (
              <section key={day} aria-label={formatDate(day, 'full')} className="grid gap-4 sm:grid-cols-[auto_1fr]">
                <CalendarLeaf date={day} />
                <div>
                  <h2 className="mb-2 font-bold">{day === now ? t('provider.today') : formatDate(day, 'full')}</h2>
                  {bookings.length === 0 ? (
                    <p className="text-ink-soft">{t('provider.nothingToday')}</p>
                  ) : (
                    <ul className="grid gap-2">
                      {bookings.map((b) => (
                        <BookingRow key={b.id} booking={b} />
                      ))}
                    </ul>
                  )}
                </div>
              </section>
            );
          })}
        </div>
      )}
      <ManualBookingDialog open={open} onClose={() => setOpen(false)} />
    </>
  );
}

export const bookingStatuses: Schemas['BookingStatus'][] = ['pending', 'confirmed', 'completed', 'cancelled', 'expired', 'no_show'];

export function ProviderBookingsPage() {
  const { t } = useTranslation();
  const provider = useProvider();
  usePageMeta({ title: t('provider.nav.bookings') });
  const [params, setParams] = useSearchParams();
  const [open, setOpen] = useState(false);
  const status = bookingStatuses.find((s) => s === params.get('status'));
  const { people, several, nameOf } = useTeam();
  const query = { q: params.get('q') ?? undefined, status, staff_id: people.find((p) => p.id === params.get('staff'))?.id, from: params.get('from') ?? undefined, to: params.get('to') ?? undefined };
  const { data, error, isPending, refetch } = api.useQuery('get', '/api/providers/{providerId}/bookings', {
    params: { path: { providerId: provider.id }, query: { ...query, page: Number(params.get('page')) || 1, limit: 20 } }
  });
  const set = (changes: Record<string, string>) =>
    setParams((previous) => {
      const next = new URLSearchParams(previous);
      if (!('page' in changes)) next.delete('page');
      for (const [k, v] of Object.entries(changes)) {
        if (v) next.set(k, v);
        else next.delete(k);
      }
      return next;
    });
  const save = useMutation({
    mutationFn: () => {
      const file = new URLSearchParams({ locale: currentLanguage(), from: query.from ?? addDays(today(provider.timezone), -180), to: query.to ?? addDays(today(provider.timezone), 180) });
      if (status) file.set('status', status);
      return download(`/api/providers/${provider.id}/export/bookings?${file}`, 'bookings.csv');
    }
  });
  return (
    <>
      <PageHeader
        title={t('provider.nav.bookings')}
        action={
          <>
            <Button variant="secondary" busy={save.isPending} onClick={() => save.mutate()}>
              <Download aria-hidden />
              {t('provider.export')}
            </Button>
            <Button onClick={() => setOpen(true)}>
              <CalendarPlus aria-hidden />
              {t('provider.manualAction')}
            </Button>
          </>
        }
      />
      <ProviderWaitlist providerId={provider.id} />
      <ErrorAlert error={save.error} className="mb-4" />
      <div className="mb-5 grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <Field label={t('common.search')}>
          {(p) => (
            <Input
              {...p}
              key={query.q}
              type="search"
              placeholder={t('provider.searchBookings')}
              defaultValue={query.q}
              onBlur={(e) => e.target.value !== (query.q ?? '') && set({ q: e.target.value })}
              onKeyDown={(e) => e.key === 'Enter' && e.currentTarget.blur()}
            />
          )}
        </Field>
        <Field label={t('common.status')}>
          {(p) => (
            <Select {...p} value={status ?? ''} onChange={(e) => set({ status: e.target.value })}>
              <option value="">{t('common.all')}</option>
              {bookingStatuses.map((s) => (
                <option key={s} value={s}>
                  {t(`booking.status.${s}`)}
                </option>
              ))}
            </Select>
          )}
        </Field>
        {several && (
          <Field label={t('team.person')}>
            {(p) => (
              <Select {...p} value={query.staff_id ?? ''} onChange={(e) => set({ staff: e.target.value })}>
                <option value="">{t('common.all')}</option>
                {people.map((m) => (
                  <option key={m.id} value={m.id}>
                    {nameOf(m)}
                  </option>
                ))}
              </Select>
            )}
          </Field>
        )}
        <Field label={t('common.from')}>{(p) => <Input {...p} type="date" value={query.from ?? ''} onChange={(e) => set({ from: e.target.value })} />}</Field>
        <Field label={t('common.to')}>{(p) => <Input {...p} type="date" value={query.to ?? ''} onChange={(e) => set({ to: e.target.value })} />}</Field>
      </div>
      {isPending && <Loading className="h-20" />}
      {error && <LoadError error={error} retry={() => void refetch()} />}
      {data?.bookings.length === 0 && <EmptyState title={t('provider.noBookings')} />}
      {data && data.bookings.length > 0 && (
        <DataTable
          caption={t('provider.nav.bookings')}
          rows={data.bookings}
          rowKey={(b) => b.id}
          columns={[
            {
              header: t('booking.when'),
              cell: (b) => (
                <Link to={`/dashboard/bookings/${b.id}`} className="font-semibold text-brand hover:underline">
                  {formatDate(b.booking_date, 'short')}, {b.start_time}
                </Link>
              )
            },
            { header: t('provider.customer'), cell: (b) => b.customer_name || '–' },
            { header: t('booking.service'), cell: (b) => b.service_name },
            ...(several ? [{ header: t('team.person'), cell: (b: Booking) => b.staff_name || '–' }] : []),
            { header: t('common.status'), cell: (b) => <BookingBadge status={b.status} offer={b.is_offer} /> },
            { header: t('booking.total'), numeric: true, cell: (b) => (b.price ? rupiah(b.price) : t('common.free')) }
          ]}
        />
      )}
      {data && <Pagination meta={data.pagination} onPage={(page) => set({ page: String(page) })} />}
      <ManualBookingDialog open={open} onClose={() => setOpen(false)} />
    </>
  );
}

function CancelByProvider({ booking, onClose }: { booking: Booking; onClose: () => void }) {
  const { t } = useTranslation();
  const [reason, setReason] = useState('');
  const [closeTime, setCloseTime] = useState(true);
  const cancel = api.useMutation('post', '/api/bookings/{bookingId}/cancel', {
    onSuccess: () => {
      toast.success(t('booking.cancelled'));
      void refreshPaths('/api/providers/{providerId}');
      onClose();
    }
  });
  return (
    <ConfirmDialog
      open
      onClose={onClose}
      title={t('booking.cancelTitle')}
      confirm={t('booking.cancelConfirm')}
      disabled={!reason.trim()}
      busy={cancel.isPending}
      onConfirm={() => cancel.mutate({ params: { path: { bookingId: booking.id } }, body: { reason, close_time: closeTime } })}
    >
      {booking.refund_on_cancel > 0 && <Alert tone="warning">{t('provider.cancelRefund', { amount: rupiah(booking.refund_on_cancel) })}</Alert>}
      <Field label={t('booking.cancelReason')} hint={booking.source === 'online' ? t('provider.cancelReasonHint') : undefined}>
        {(p) => <Textarea {...p} maxLength={500} value={reason} onChange={(e) => setReason(e.target.value)} />}
      </Field>
      <SwitchRow label={t('provider.closeTime')} hint={t('provider.closeTimeHint')} checked={closeTime} onChange={setCloseTime} />
      <ErrorAlert error={cancel.error} />
    </ConfirmDialog>
  );
}

function MoveManual({ booking, onClose }: { booking: Booking; onClose: () => void }) {
  const { t } = useTranslation();
  const provider = useProvider();
  const [date, setDate] = useState(booking.booking_date);
  const [start, setStart] = useState(booking.start_time);
  const move = api.useMutation('put', '/api/providers/{providerId}/bookings/{bookingId}', {
    onSuccess: () => {
      toast.success(t('booking.moved'));
      void refreshPaths('/api/providers/{providerId}');
      onClose();
    }
  });
  return (
    <ConfirmDialog
      open
      variant="primary"
      onClose={onClose}
      title={t('booking.moveTitle')}
      confirm={t('common.save')}
      disabled={!date || !start}
      busy={move.isPending}
      onConfirm={() => move.mutate({ params: { path: { providerId: provider.id, bookingId: booking.id } }, body: { date, start_time: start } })}
    >
      <div className="grid grid-cols-2 gap-4">
        <Field label={t('booking.date')}>{(p) => <Input {...p} type="date" min={today(provider.timezone)} value={date} onChange={(e) => setDate(e.target.value)} />}</Field>
        <Field label={t('provider.startTime', { zone: provider.timezone_label })}>{(p) => <TimeSelect {...p} step={5} value={start} onChange={(e) => setStart(e.target.value)} />}</Field>
      </div>
      <ErrorAlert error={move.error} />
    </ConfirmDialog>
  );
}

function Assign({ booking, onClose }: { booking: Booking; onClose: () => void }) {
  const { t } = useTranslation();
  const provider = useProvider();
  const { people, nameOf } = useTeam();
  const others = people.filter((p) => p.id !== booking.staff_id && p.is_active);
  const [chosen, setChosen] = useState('');
  const assign = api.useMutation('put', '/api/providers/{providerId}/bookings/{bookingId}/staff', {
    onSuccess: () => {
      toast.success(t('team.assigned'));
      void refreshPaths('/api/providers/{providerId}');
      onClose();
    }
  });
  return (
    <ConfirmDialog
      open
      variant="primary"
      onClose={onClose}
      title={t('team.assignTitle')}
      description={booking.source === 'online' ? t('team.assignBody') : undefined}
      confirm={t('team.assign')}
      disabled={!chosen}
      busy={assign.isPending}
      onConfirm={() => assign.mutate({ params: { path: { providerId: provider.id, bookingId: booking.id } }, body: { staff_id: chosen } })}
    >
      <Field label={t('team.person')}>
        {(p) => (
          <Select {...p} value={chosen} onChange={(e) => setChosen(e.target.value)}>
            <option value="">{t('team.pick')}</option>
            {others.map((m) => (
              <option key={m.id} value={m.id}>
                {nameOf(m)}
              </option>
            ))}
          </Select>
        )}
      </Field>
      <ErrorAlert error={assign.error} />
    </ConfirmDialog>
  );
}

export function ProviderBookingPage() {
  const { t } = useTranslation();
  const provider = useProvider();
  const { id = '' } = useParams();
  const bookingId = /^\d+$/.test(id) ? Number(id) : 0;
  const [dialog, setDialog] = useState<'cancel' | 'move' | 'assign' | null>(null);
  const { several } = useTeam();
  const { data, error, isPending, refetch, dataUpdatedAt } = api.useQuery('get', '/api/providers/{providerId}/bookings/{bookingId}', { params: { path: { providerId: provider.id, bookingId } } });
  usePageMeta({ title: t('provider.bookingTitle', { id }) });
  const done = { onSuccess: () => void refreshPaths('/api/providers/{providerId}') };
  const complete = api.useMutation('post', '/api/bookings/{bookingId}/complete', done);
  const noShow = api.useMutation('post', '/api/bookings/{bookingId}/no-show', done);
  if (isPending) return <PageLoading />;
  if ((error as unknown) instanceof ApiError && (error as unknown as ApiError).status === 404) return <NotFoundPage />;
  if (error) return <LoadError error={error} retry={() => void refetch()} />;
  const { booking } = data;
  const started = new Date(booking.starts_at).getTime() <= dataUpdatedAt;
  const action = { params: { path: { bookingId } } };
  return (
    <>
      <PageHeader title={booking.customer_name || t('provider.bookingTitle', { id })} back={{ to: '/dashboard/bookings', label: t('provider.nav.bookings') }}>
        {booking.service_name}
      </PageHeader>
      <div className="grid max-w-2xl gap-4">
        <Card className="flex gap-5">
          <CalendarLeaf date={booking.booking_date} />
          <div className="grid min-w-0 flex-1 gap-4">
            <div className="flex flex-wrap gap-2">
              <BookingBadge status={booking.status} offer={booking.is_offer} />
              <PaymentBadge status={booking.payment_status} />
              {booking.source === 'manual' && <Badge>{t('provider.manual')}</Badge>}
              {booking.series_id !== undefined && <Badge>{t('series.badge')}</Badge>}
            </div>
            <Facts
              items={[
                [t('booking.time'), `${booking.start_time}–${booking.end_time} ${booking.timezone_label}`],
                [t('team.person'), booking.staff_name],
                [
                  t('booking.phone'),
                  booking.customer_phone && (
                    <a key="phone" href={`tel:${booking.customer_phone.replace(/[^+\d]/g, '')}`} className="text-brand hover:underline">
                      {booking.customer_phone}
                    </a>
                  )
                ],
                [t('promo.discount'), booking.discount > 0 && `${booking.promo_code}, ${rupiah(-booking.discount)}`],
                [t('booking.total'), booking.price ? rupiah(booking.price) : t('common.free')],
                [t('provider.customerNotes'), booking.customer_notes],
                [t('booking.number'), `#${booking.id}`],
                [t('provider.bookedAt'), formatInstant(booking.created_at)],
                [t('booking.cancelReason'), booking.status === 'cancelled' && booking.cancellation_reason],
                [t('booking.cancelledBy'), booking.cancelled_by && t(`booking.by.${booking.cancelled_by}`)]
              ]}
            />
          </div>
        </Card>
        <ErrorAlert error={complete.error ?? noShow.error} />
        {(booking.status === 'confirmed' || booking.status === 'pending') && (
          <div className="flex flex-wrap gap-2">
            {booking.status === 'confirmed' && started && (
              <>
                <Button busy={complete.isPending} onClick={() => complete.mutate(action)}>
                  {t('provider.markCompleted')}
                </Button>
                <Button variant="secondary" busy={noShow.isPending} onClick={() => noShow.mutate(action)}>
                  {t('provider.markNoShow')}
                </Button>
              </>
            )}
            {booking.source === 'manual' && booking.status === 'confirmed' && (
              <Button variant="secondary" onClick={() => setDialog('move')}>
                {t('booking.move')}
              </Button>
            )}
            {several && booking.status === 'confirmed' && !started && (
              <Button variant="secondary" onClick={() => setDialog('assign')}>
                {t('team.assign')}
              </Button>
            )}
            <Button variant="dangerQuiet" onClick={() => setDialog('cancel')}>
              {t('booking.cancel')}
            </Button>
          </div>
        )}
      </div>
      {dialog === 'cancel' && <CancelByProvider booking={booking} onClose={() => setDialog(null)} />}
      {dialog === 'move' && <MoveManual booking={booking} onClose={() => setDialog(null)} />}
      {dialog === 'assign' && <Assign booking={booking} onClose={() => setDialog(null)} />}
    </>
  );
}

const serviceSchema = z.object({
  name: requiredText(),
  description: optionalText(1000),
  duration: z.string().regex(/^\d+$/, 'required').refine((v) => Number(v) >= 5 && Number(v) <= 720, 'duration'),
  price: z.string().regex(/^\d{1,8}$/, 'price'),
  is_active: z.boolean()
});

function ServiceDialog({ service, onClose }: { service: Schemas['Service'] | null; onClose: () => void }) {
  const { t } = useTranslation();
  const provider = useProvider();
  const fieldError = useFieldError();
  const form = useZodForm(serviceSchema, {
    name: service?.name ?? '',
    description: service?.description ?? '',
    duration: String(service?.duration ?? 60),
    price: String(service?.price ?? ''),
    is_active: service?.is_active ?? true
  });
  const callbacks = {
    onSuccess: () => {
      toast.success(t('common.saved'));
      void refreshPaths('/api/providers');
      onClose();
    },
    onError: (error: unknown) => void applyServerErrors(error, form)
  };
  const create = api.useMutation('post', '/api/providers/{providerId}/services', callbacks);
  const update = api.useMutation('put', '/api/providers/{providerId}/services/{serviceId}', callbacks);
  const { errors } = form.formState;
  return (
    <Dialog open onClose={onClose} title={service ? t('provider.editService') : t('provider.newService')}>
      <form
        noValidate
        className="grid gap-4"
        onSubmit={form.handleSubmit((values) => {
          const body = { ...values, duration: Number(values.duration), price: Number(values.price), sort_order: service?.sort_order ?? 0 };
          const path = { providerId: provider.id };
          if (service) update.mutate({ params: { path: { ...path, serviceId: service.id } }, body });
          else create.mutate({ params: { path }, body });
        })}
      >
        <Field label={t('provider.serviceName')} error={fieldError(errors.name)}>
          {(p) => <Input {...p} {...form.register('name')} />}
        </Field>
        <Field label={t('provider.description')} optional error={fieldError(errors.description)}>
          {(p) => <Textarea {...p} {...form.register('description')} />}
        </Field>
        <div className="grid grid-cols-2 gap-4">
          <Field label={t('provider.duration')} error={fieldError(errors.duration)}>
            {(p) => <Input {...p} inputMode="numeric" {...form.register('duration')} />}
          </Field>
          <Field label={t('provider.price')} hint={t('provider.priceHint')} error={fieldError(errors.price)}>
            {(p) => <Input {...p} inputMode="numeric" {...form.register('price')} />}
          </Field>
        </div>
        <Checkbox label={t('provider.serviceActive')} {...form.register('is_active')} />
        {service && <p className="text-sm text-ink-soft">{t('provider.serviceChangeNote')}</p>}
        <ErrorAlert error={create.error ?? update.error} />
        <Button type="submit" busy={create.isPending || update.isPending}>
          {t('common.save')}
        </Button>
      </form>
    </Dialog>
  );
}

export function ServicesPage() {
  const { t } = useTranslation();
  const provider = useProvider();
  const duration = useDuration();
  usePageMeta({ title: t('provider.nav.services') });
  const [page, setPage] = useState(1);
  const [editing, setEditing] = useState<Schemas['Service'] | 'new' | null>(null);
  const [deleting, setDeleting] = useState<Schemas['Service'] | null>(null);
  const { data, error, isPending, refetch } = api.useQuery('get', '/api/providers/{providerId}/services', { params: { path: { providerId: provider.id }, query: { page, limit: 50 } } });
  const remove = api.useMutation('delete', '/api/providers/{providerId}/services/{serviceId}', {
    onSuccess: () => {
      toast.success(t('provider.serviceDeleted'));
      void refreshPaths('/api/providers');
      setDeleting(null);
    }
  });
  const add = (
    <Button onClick={() => setEditing('new')}>
      <Plus aria-hidden />
      {t('provider.newService')}
    </Button>
  );
  return (
    <>
      <PageHeader title={t('provider.nav.services')} action={add} />
      {isPending && <Loading className="h-20" />}
      {error && <LoadError error={error} retry={() => void refetch()} />}
      {data?.services.length === 0 && (
        <EmptyState title={t('provider.noServices')} action={add}>
          {t('provider.noServicesHint')}
        </EmptyState>
      )}
      <ul className="grid gap-3">
        {data?.services.map((s) => (
          <li key={s.id} className="flex flex-wrap items-center gap-3 rounded-2xl border bg-surface p-4">
            <div className="min-w-0 flex-1 basis-60">
              <h2 className="flex flex-wrap items-center gap-2 font-bold">
                {s.name}
                {!s.is_active && <Badge>{t('provider.hidden')}</Badge>}
              </h2>
              {s.description && <p className="text-[0.95rem] text-ink-soft">{s.description}</p>}
              <p className="text-[0.95rem]">
                {duration(s.duration)} · {s.price ? rupiah(s.price) : t('common.free')}
              </p>
            </div>
            <Button variant="quiet" size="icon" aria-label={t('provider.editNamed', { name: s.name })} onClick={() => setEditing(s)}>
              <Pencil aria-hidden />
            </Button>
            <Button variant="dangerQuiet" size="icon" aria-label={t('provider.deleteNamed', { name: s.name })} onClick={() => setDeleting(s)}>
              <Trash2 aria-hidden />
            </Button>
          </li>
        ))}
      </ul>
      {data && <Pagination meta={data.pagination} onPage={setPage} />}
      {editing && <ServiceDialog service={editing === 'new' ? null : editing} onClose={() => setEditing(null)} />}
      <ConfirmDialog
        open={deleting !== null}
        onClose={() => setDeleting(null)}
        title={t('provider.deleteNamed', { name: deleting?.name ?? '' })}
        description={t('provider.deleteServiceBody')}
        confirm={t('common.delete')}
        busy={remove.isPending}
        onConfirm={() => deleting && remove.mutate({ params: { path: { providerId: provider.id, serviceId: deleting.id } } })}
      >
        <ErrorAlert error={remove.error} />
      </ConfirmDialog>
    </>
  );
}

function Exceptions() {
  const { t } = useTranslation();
  const provider = useProvider();
  const path = { providerId: provider.id };
  const now = today(provider.timezone);
  const { people, several, nameOf } = useTeam();
  const empty = { date: '', end_date: '', whole: true, start_time: '', end_time: '', is_available: false, reason: '', staff: '' };
  const [draft, setDraft] = useState(empty);
  const [page, setPage] = useState(1);
  const { data, error, isPending, refetch } = api.useQuery('get', '/api/providers/{providerId}/exceptions', { params: { path, query: { page, limit: 20 } } });
  const refresh = () => void refreshPaths('/api/providers/{providerId}');
  const add = api.useMutation('post', '/api/providers/{providerId}/exceptions', {
    onSuccess: () => {
      setDraft(empty);
      refresh();
    }
  });
  const remove = api.useMutation('delete', '/api/providers/{providerId}/exceptions/{exceptionId}', { onSuccess: refresh });
  const timed = draft.is_available || !draft.whole;
  return (
    <Card>
      <h2 className="text-xl font-bold">{t('provider.exceptions')}</h2>
      <p className="mb-4 text-ink-soft">{t('provider.exceptionsHint')}</p>
      <form
        className="mb-6 grid gap-4 rounded-xl bg-sunken p-4"
        onSubmit={(e) => {
          e.preventDefault();
          add.mutate({
            params: { path },
            body: {
              date: draft.date,
              end_date: draft.end_date || undefined,
              start_time: timed ? draft.start_time : undefined,
              end_time: timed ? draft.end_time : undefined,
              is_available: draft.is_available,
              reason: draft.reason,
              staff_id: draft.staff || undefined
            }
          });
        }}
      >
        {several && (
          <Field label={t('team.who')}>
            {(p) => (
              <Select {...p} value={draft.staff} onChange={(e) => setDraft((d) => ({ ...d, staff: e.target.value }))}>
                <option value="">{t('team.everybody')}</option>
                {people.map((m) => (
                  <option key={m.id} value={m.id}>
                    {nameOf(m)}
                  </option>
                ))}
              </Select>
            )}
          </Field>
        )}
        <Field label={t('provider.exceptionKind')}>
          {(p) => (
            <Select
              {...p}
              value={draft.is_available ? 'open' : draft.whole ? 'closed' : 'part'}
              onChange={(e) => setDraft((d) => ({ ...d, is_available: e.target.value === 'open', whole: e.target.value === 'closed' }))}
            >
              <option value="closed">{t('provider.kindClosed')}</option>
              <option value="part">{t('provider.kindPart')}</option>
              <option value="open">{t('provider.kindOpen')}</option>
            </Select>
          )}
        </Field>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t('common.from')}>{(p) => <Input {...p} type="date" required min={now} value={draft.date} onChange={(e) => setDraft((d) => ({ ...d, date: e.target.value }))} />}</Field>
          <Field label={t('provider.until')} optional>
            {(p) => <Input {...p} type="date" min={draft.date || now} value={draft.end_date} onChange={(e) => setDraft((d) => ({ ...d, end_date: e.target.value }))} />}
          </Field>
          {timed && (
            <>
              <Field label={t('provider.fromTime')}>{(p) => <TimeSelect {...p} required value={draft.start_time} onChange={(e) => setDraft((d) => ({ ...d, start_time: e.target.value }))} />}</Field>
              <Field label={t('provider.toTime')}>{(p) => <TimeSelect {...p} required endOfDay value={draft.end_time} onChange={(e) => setDraft((d) => ({ ...d, end_time: e.target.value }))} />}</Field>
            </>
          )}
        </div>
        <Field label={t('provider.reason')} optional hint={t('provider.reasonHint')}>
          {(p) => <Input {...p} maxLength={200} value={draft.reason} onChange={(e) => setDraft((d) => ({ ...d, reason: e.target.value }))} />}
        </Field>
        <ErrorAlert error={add.error} />
        <Button type="submit" className="justify-self-start" busy={add.isPending}>
          {t('common.add')}
        </Button>
      </form>
      {isPending && <Loading className="h-12" />}
      {error && <LoadError error={error} retry={() => void refetch()} />}
      {data?.exceptions.length === 0 && <p className="text-ink-soft">{t('provider.noExceptions')}</p>}
      <ErrorAlert error={remove.error} />
      <ul className="divide-y">
        {data?.exceptions.map((e) => (
          <li key={e.id} className="flex items-center gap-3 py-2">
            <div className="flex-1">
              <p className="font-semibold">{formatDate(e.date, 'full')}</p>
              <p className="text-sm text-ink-soft">
                {[e.start_time ? `${e.is_available ? t('provider.extraHours') : t('discovery.closed')} ${e.start_time}–${e.end_time}` : t('provider.closedAllDay'), e.reason, several && (people.find((m) => m.id === e.staff_id)?.name ?? (e.staff_id ? '' : t('team.everybody')))]
                  .filter(Boolean).join(' · ')}
              </p>
            </div>
            <Button
              variant="dangerQuiet"
              size="icon"
              aria-label={t('provider.removeException', { date: formatDate(e.date) })}
              busy={remove.isPending && remove.variables.params.path.exceptionId === e.id}
              onClick={() => remove.mutate({ params: { path: { ...path, exceptionId: e.id } } })}
            >
              <Trash2 aria-hidden />
            </Button>
          </li>
        ))}
      </ul>
      {data && <Pagination meta={data.pagination} onPage={setPage} />}
    </Card>
  );
}

export function HoursPage() {
  const { t } = useTranslation();
  const provider = useProvider();
  usePageMeta({ title: t('provider.nav.hours') });
  const [params, setParams] = useSearchParams();
  const team = useTeam();
  const person = team.people.find((p) => p.id === params.get('staff')) ?? team.people[0];
  const path = { providerId: provider.id, staffId: person?.id ?? '' };
  const { data, error, isPending, refetch, dataUpdatedAt } = api.useQuery(
    'get',
    '/api/providers/{providerId}/staff/{staffId}/hours',
    { params: { path } },
    { enabled: Boolean(person), refetchOnWindowFocus: false, refetchOnReconnect: false }
  );
  const save = api.useMutation('put', '/api/providers/{providerId}/staff/{staffId}/hours', {
    onSuccess: () => {
      toast.success(t('common.saved'));
      void refreshPaths('/api/providers');
    }
  });
  return (
    <>
      <PageHeader title={t('provider.nav.hours')}>{t('provider.hoursZone', { zone: provider.timezone_label })}</PageHeader>
      <div className="grid gap-6">
        <Card>
          <h2 className="text-xl font-bold">{t('provider.weekly')}</h2>
          <p className="text-ink-soft">{t('provider.weeklyHint')}</p>
          {team.several && person && (
            <Field label={t('team.whose')} className="mt-4 max-w-xs">
              {(p) => (
                <Select {...p} value={person.id} onChange={(e) => setParams({ staff: e.target.value }, { replace: true })}>
                  {team.people.map((m) => (
                    <option key={m.id} value={m.id}>
                      {team.nameOf(m)}
                    </option>
                  ))}
                </Select>
              )}
            </Field>
          )}
          {team.error && <LoadError error={team.error} retry={team.refetch} />}
          {isPending && <Loading className="h-12" rows={7} />}
          {error && <LoadError error={error} retry={() => void refetch()} />}
          {data && <HoursEditor key={`${person?.id} ${dataUpdatedAt}`} initial={data.hours} busy={save.isPending} onSave={(hours) => save.mutate({ params: { path }, body: { hours } })} />}
          <ErrorAlert error={save.error} className="mt-4" />
        </Card>
        <Exceptions />
      </div>
    </>
  );
}

export function CustomersPage() {
  const { t } = useTranslation();
  const provider = useProvider();
  usePageMeta({ title: t('provider.nav.customers') });
  const [params, setParams] = useSearchParams();
  const q = params.get('q') ?? '';
  const { data, error, isPending, refetch } = api.useQuery('get', '/api/providers/{providerId}/customers', {
    params: { path: { providerId: provider.id }, query: { q: q || undefined, page: Number(params.get('page')) || 1, limit: 20 } }
  });
  const visit = (at?: string) => (at ? formatInstant(at) : '–');
  return (
    <>
      <PageHeader title={t('provider.nav.customers')}>{t('provider.customersHint')}</PageHeader>
      <form
        role="search"
        className="mb-5 grid grid-cols-[1fr_auto] gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          setParams({ q: formText(e.currentTarget, 'q') });
        }}
      >
        <Input name="q" type="search" key={q} defaultValue={q} aria-label={t('provider.searchCustomers')} placeholder={t('provider.searchCustomers')} />
        <Button type="submit">{t('common.search')}</Button>
      </form>
      {isPending && <Loading className="h-16" />}
      {error && <LoadError error={error} retry={() => void refetch()} />}
      {data?.customers.length === 0 && <EmptyState title={q ? t('common.nothingFound') : t('provider.noCustomers')} />}
      {data && data.customers.length > 0 && (
        <DataTable
          caption={t('provider.nav.customers')}
          rows={data.customers}
          rowKey={(c) => `${c.name}|${c.phone}|${c.has_account}|${c.bookings}|${c.last_visit_at ?? c.next_visit_at}`}
          columns={[
            {
              header: t('provider.customer'),
              cell: (c) => (
                <>
                  <span className="font-semibold">{c.name}</span>
                  {!c.has_account && <span className="block text-sm text-ink-soft">{t('provider.manual')}</span>}
                </>
              )
            },
            { header: t('booking.phone'), cell: (c) => c.phone || '–' },
            { header: t('provider.visits'), numeric: true, cell: (c) => count(c.completed) },
            { header: t('provider.noShows'), numeric: true, cell: (c) => count(c.no_show) },
            { header: t('provider.lastVisit'), cell: (c) => visit(c.last_visit_at) },
            { header: t('provider.nextVisit'), cell: (c) => visit(c.next_visit_at) }
          ]}
        />
      )}
      {data && <Pagination meta={data.pagination} onPage={(page) => setParams({ ...(q && { q }), page: String(page) })} />}
    </>
  );
}

function ReplyForm({ review }: { review: Schemas['Review'] }) {
  const { t } = useTranslation();
  const [text, setText] = useState<string | null>(null);
  const save = api.useMutation('put', '/api/reviews/{reviewId}/reply', {
    onSuccess: () => {
      setText(null);
      toast.success(t('common.saved'));
      void refreshPaths('/api/providers');
    }
  });
  if (text === null) {
    return (
      <Button variant="quiet" size="sm" className="justify-self-start" onClick={() => setText(review.reply ?? '')}>
        {review.reply ? t('review.editReply') : t('review.reply')}
      </Button>
    );
  }
  return (
    <form
      className="grid gap-3"
      onSubmit={(e) => {
        e.preventDefault();
        save.mutate({ params: { path: { reviewId: review.id } }, body: { reply: text } });
      }}
    >
      <Field label={t('review.yourReply')} hint={t('review.replyHint')}>
        {(p) => <Textarea {...p} maxLength={1000} value={text} onChange={(e) => setText(e.target.value)} />}
      </Field>
      <ErrorAlert error={save.error} />
      <div className="flex gap-2">
        <Button type="submit" size="sm" busy={save.isPending}>
          {t('common.save')}
        </Button>
        <Button variant="quiet" size="sm" onClick={() => setText(null)}>
          {t('common.cancel')}
        </Button>
      </div>
    </form>
  );
}

export function ProviderReviewsPage() {
  const { t } = useTranslation();
  const provider = useProvider();
  usePageMeta({ title: t('provider.nav.reviews') });
  return (
    <>
      <PageHeader title={t('provider.nav.reviews')} />
      <ReviewList own providerId={provider.id} actions={(review) => <ReplyForm review={review} />} />
    </>
  );
}

const whole = (min: number, max: number) =>
  z
    .string()
    .regex(/^\d+$/, 'required')
    .refine((v) => Number(v) >= min && Number(v) <= max, 'range');
const rulesSchema = z.object({ min_notice_hours: whole(0, 720), max_advance_days: whole(1, 365), buffer_minutes: whole(0, 240), cancellation_cutoff_hours: whole(0, 720) });

function Rules() {
  const { t } = useTranslation();
  const provider = useProvider();
  const fieldError = useFieldError();
  const { rules } = provider;
  const form = useZodForm(rulesSchema, {
    min_notice_hours: String(Math.round(rules.min_notice_minutes / 60)),
    max_advance_days: String(rules.max_advance_days),
    buffer_minutes: String(rules.buffer_minutes),
    cancellation_cutoff_hours: String(rules.cancellation_cutoff_hours)
  });
  const [series, setSeries] = useState(rules.allow_series);
  const save = api.useMutation('put', '/api/providers/{providerId}/rules', {
    onSuccess: () => {
      toast.success(t('common.saved'));
      void refreshPaths('/api/providers');
    }
  });
  const { errors } = form.formState;
  const fields = ['min_notice_hours', 'max_advance_days', 'buffer_minutes', 'cancellation_cutoff_hours'] as const;
  return (
    <Card>
      <h2 className="text-xl font-bold">{t('provider.rules')}</h2>
      <p className="mb-4 text-ink-soft">{t('provider.rulesHint')}</p>
      <form
        noValidate
        className="grid gap-4 sm:grid-cols-2"
        onSubmit={form.handleSubmit((v) =>
          save.mutate({
            params: { path: { providerId: provider.id } },
            body: {
              min_notice_minutes: Number(v.min_notice_hours) * 60,
              max_advance_days: Number(v.max_advance_days),
              buffer_minutes: Number(v.buffer_minutes),
              cancellation_cutoff_hours: Number(v.cancellation_cutoff_hours),
              allow_series: series
            }
          })
        )}
      >
        {fields.map((name) => (
          <Field key={name} label={t(`provider.rule.${name}`)} hint={t(`provider.ruleHint.${name}`)} error={fieldError(errors[name])}>
            {(p) => <Input {...p} inputMode="numeric" {...form.register(name)} />}
          </Field>
        ))}
        <div className="grid gap-3 sm:col-span-2">
          <SwitchRow label={t('provider.allowSeries')} hint={t('provider.allowSeriesHint')} checked={series} onChange={setSeries} />
          <ErrorAlert error={save.error} />
          <Button type="submit" className="justify-self-start" busy={save.isPending}>
            {t('common.save')}
          </Button>
        </div>
      </form>
    </Card>
  );
}

export function ProfilePage() {
  const { t } = useTranslation();
  const provider = useProvider();
  usePageMeta({ title: t('provider.nav.profile') });
  const path = { providerId: provider.id };
  const saved = {
    onSuccess: () => {
      toast.success(t('common.saved'));
      void refreshPaths('/api/providers');
    }
  };
  const save = api.useMutation('put', '/api/providers/{providerId}', saved);
  const resubmit = api.useMutation('post', '/api/providers/{providerId}/resubmit', saved);
  const body = {
    business_name: provider.business_name,
    category: provider.category.slug,
    description: provider.description,
    address: provider.address,
    city: provider.city,
    phone: provider.phone,
    timezone: provider.timezone
  };
  return (
    <>
      <PageHeader title={t('provider.nav.profile')} />
      <div className="grid gap-6">
        {provider.status === 'rejected' && (
          <Card className="grid justify-items-start gap-3">
            <h2 className="text-xl font-bold">{t('provider.resubmitTitle')}</h2>
            <p>{t('provider.resubmitBody')}</p>
            <ErrorAlert error={resubmit.error} />
            <Button busy={resubmit.isPending} onClick={() => resubmit.mutate({ params: { path } })}>
              {t('provider.resubmit')}
            </Button>
          </Card>
        )}
        <Card>
          <h2 className="mb-4 text-xl font-bold">{t('provider.photos')}</h2>
          <Photos provider={provider} />
        </Card>
        <Card>
          <h2 className="mb-4 text-xl font-bold">{t('provider.about')}</h2>
          <ProfileForm
            key={provider.id}
            profile={provider}
            submit={t('common.save')}
            busy={save.isPending}
            error={save.error}
            onSubmit={(values) => save.mutate({ params: { path }, body: { ...values, is_active: provider.is_active } })}
          />
        </Card>
        <Rules key={JSON.stringify(provider.rules)} />
        {provider.status === 'approved' && <WidgetCard provider={provider} />}
        <Card>
          <SwitchRow
            label={t('provider.acceptBookings')}
            hint={t('provider.acceptBookingsHint')}
            checked={provider.is_active}
            disabled={save.isPending}
            onChange={(is_active) => save.mutate({ params: { path }, body: { ...body, is_active } })}
          />
        </Card>
      </div>
    </>
  );
}
