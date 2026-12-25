import { MapPin, Phone, Printer } from 'lucide-react';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useLocation, useNavigate, useParams, useSearchParams } from 'react-router';
import { toast } from 'sonner';
import { api, type Schemas } from '@/api/client';
import { ApiError } from '@/api/errors';
import { NotFoundPage } from '@/app/status-pages';
import { CalendarLeaf } from '@/components/calendar-leaf';
import { StarPicker } from '@/components/rating';
import { Button } from '@/components/ui/button';
import { ConfirmDialog, Dialog } from '@/components/ui/dialog';
import { Alert, EmptyState, ErrorAlert, Loading, LoadError, PageLoading } from '@/components/ui/feedback';
import { Field, Textarea } from '@/components/ui/form';
import { Card, Facts, PageHeader, Pagination, Tabs } from '@/components/ui/layout';
import { ReviewItem } from '@/features/review/review-list';
import { formatDate, formatDeadline, formatInstant, rupiah } from '@/lib/format';
import { usePageMeta } from '@/lib/page';
import { queryClient, refreshPaths } from '@/lib/query';
import { useSession } from '@/lib/session';
import { openPayment } from './payment';
import { type Scope, ScopeChoice, SeriesCard, SeriesError, useSeries } from './series';
import { SlotPicker } from './slot-picker';
import { BookingBadge, PaymentBadge } from './status';
import { useCountdown } from './use-countdown';
import { WaitlistTab } from './waitlist';

type Booking = Schemas['CustomerBooking'];

function BookingCard({ booking }: { booking: Booking }) {
  const { t } = useTranslation();
  return (
    <article className="relative flex gap-4 rounded-2xl border bg-surface p-4 hover:shadow-sheet">
      <CalendarLeaf date={booking.booking_date} />
      <div className="grid min-w-0 flex-1 content-start gap-1">
        <div className="flex flex-wrap items-center gap-2">
          <BookingBadge status={booking.status} offer={booking.is_offer} />
          {(booking.payment_status === 'refund_pending' || booking.payment_status === 'refunded') && <PaymentBadge status={booking.payment_status} />}
        </div>
        <h2 className="text-lg leading-snug font-bold">
          <Link to={`/bookings/${booking.id}`} className="after:absolute after:inset-0">
            {booking.service_name}
          </Link>
        </h2>
        <p>{booking.provider_name}</p>
        <p className="text-sm text-ink-soft">
          {booking.start_time}–{booking.end_time} {booking.timezone_label}
        </p>
        {booking.status === 'pending' && <p className="text-sm font-semibold text-sun-ink">{t('booking.payNow')}</p>}
        {booking.terms.can_review && <p className="text-sm font-semibold text-brand">{t('review.write')}</p>}
      </div>
    </article>
  );
}

export function BookingsPage() {
  const { t } = useTranslation();
  usePageMeta({ title: t('booking.mine') });
  const [params, setParams] = useSearchParams();
  const waitlist = params.get('scope') === 'waitlist';
  const scope = params.get('scope') === 'past' ? 'past' : 'upcoming';
  const page = Number(params.get('page')) || 1;
  const { data, error, isPending, refetch } = api.useQuery('get', '/api/bookings', { params: { query: { scope, page, limit: 10 } } }, { enabled: !waitlist });
  return (
    <main className="mx-auto max-w-3xl px-4 py-8">
      <PageHeader title={t('booking.mine')} />
      <Tabs
        label={t('booking.mine')}
        value={waitlist ? 'waitlist' : scope}
        onChange={(v) => setParams({ scope: v })}
        options={[
          { value: 'upcoming', label: t('booking.upcoming') },
          { value: 'past', label: t('booking.past') },
          { value: 'waitlist', label: t('waitlist.title') }
        ]}
      >
        {waitlist && <WaitlistTab page={page} onPage={(p) => setParams({ scope: 'waitlist', page: String(p) })} />}
        {!waitlist && isPending && <Loading className="h-32" />}
        {error && <LoadError error={error} retry={() => void refetch()} />}
        {!waitlist && data?.bookings.length === 0 && (
          <EmptyState
            title={scope === 'upcoming' ? t('booking.noUpcoming') : t('booking.noPast')}
            action={
              <Button asChild>
                <Link to="/search">{t('status.findProvider')}</Link>
              </Button>
            }
          />
        )}
        <ul className="grid gap-3">
          {(waitlist ? [] : (data?.bookings ?? [])).map((b) => (
            <li key={b.id}>
              <BookingCard booking={b} />
            </li>
          ))}
        </ul>
        {!waitlist && data && <Pagination meta={data.pagination} onPage={(p) => setParams({ scope, page: String(p) })} />}
      </Tabs>
    </main>
  );
}

function useBooking() {
  const { id = '' } = useParams();
  const bookingId = /^\d+$/.test(id) ? Number(id) : 0;
  const init = { params: { path: { bookingId } } };
  const query = api.useQuery('get', '/api/bookings/{bookingId}', init, { enabled: bookingId > 0, refetchInterval: (q) => (q.state.data?.booking.status === 'pending' ? 10_000 : false) });
  const missing = bookingId === 0 || ((query.error as unknown) instanceof ApiError && (query.error as unknown as ApiError).status === 404);
  return {
    ...query,
    bookingId,
    missing,
    booking: query.data?.booking,
    update: (data: { booking: Booking }) => {
      queryClient.setQueryData(api.queryOptions('get', '/api/bookings/{bookingId}', init).queryKey, data);
      void queryClient.invalidateQueries({ queryKey: ['get', '/api/bookings'], exact: false, refetchType: 'none' });
      void refreshPaths('/api/notifications', '/api/providers/{providerId}/availability', '/api/bookings/{bookingId}/series');
    }
  };
}

/** A time from the waitlist: take it, or let the next one have it. */
function OfferPanel({ booking, onChange }: { booking: Booking; onChange: (data: { booking: Booking }) => void }) {
  const { t } = useTranslation();
  const path = { bookingId: booking.id };
  const done = (data: { booking: Booking }) => {
    onChange(data);
    void refreshPaths('/api/waitlist', '/api/bookings');
  };
  const claim = api.useMutation('post', '/api/bookings/{bookingId}/claim', {
    onSuccess: (data) => {
      done(data);
      if (data.booking.payment?.redirect_url) openPayment(data.booking.payment.redirect_url);
    },
    onError: () => void refreshPaths('/api/bookings')
  });
  const decline = api.useMutation('post', '/api/bookings/{bookingId}/cancel', { onSuccess: ({ booking: b }) => done({ booking: b as Booking }) });
  if (booking.status !== 'pending') {
    return (
      <Alert
        title={t('waitlist.offerEnded')}
        action={
          <Button asChild variant="secondary">
            <Link to={`/p/${booking.provider_slug}/book${booking.service_id ? `?service=${booking.service_id}` : ''}`}>{t('booking.bookAgain')}</Link>
          </Button>
        }
      >
        {t('waitlist.offerEndedBody')}
      </Alert>
    );
  }
  return (
    <Alert
      tone="success"
      title={t('waitlist.offerTitle', { deadline: `${formatDeadline(booking.expires_at!, booking.timezone)} ${booking.timezone_label}` })}
      action={
        <div className="flex flex-wrap gap-2">
          <Button busy={claim.isPending || claim.isSuccess} onClick={() => claim.mutate({ params: { path } })}>
            {booking.price ? t('waitlist.takeAndPay', { price: rupiah(booking.price) }) : t('waitlist.take')}
          </Button>
          <Button variant="secondary" busy={decline.isPending} onClick={() => decline.mutate({ params: { path }, body: { reason: 'waitlist' } })}>
            {t('waitlist.decline')}
          </Button>
        </div>
      }
    >
      {t('waitlist.offerBody')}
      <ErrorAlert error={claim.error ?? decline.error} className="mt-2" />
    </Alert>
  );
}

/** What the money of a booking is doing, in one sentence with the next step. */
function PaymentPanel({ booking, onChange }: { booking: Booking; onChange: (data: { booking: Booking }) => void }) {
  const { t } = useTranslation();
  const { seconds, text: left } = useCountdown(booking.status === 'pending' ? booking.expires_at : undefined, () => void refreshPaths('/api/bookings'));
  const pay = api.useMutation('post', '/api/bookings/{bookingId}/pay', {
    onSuccess: (data) => {
      onChange(data);
      if (data.booking.status === 'pending' && data.booking.payment?.redirect_url) openPayment(data.booking.payment.redirect_url);
    },
    onError: () => void refreshPaths('/api/bookings')
  });
  if (booking.is_offer) return <OfferPanel booking={booking} onChange={onChange} />;
  if (booking.status === 'pending') {
    const denied = booking.payment?.status === 'failed';
    // A later appointment of a series is held for days or weeks.
    const long = seconds > 2 * 3600;
    const deadline = booking.expires_at && `${formatDeadline(booking.expires_at, booking.timezone)} ${booking.timezone_label}`;
    return (
      <Alert
        tone="warning"
        title={denied ? t('booking.deniedTitle') : long ? t('booking.holdLongTitle', { deadline }) : t('booking.holdTitle', { time: left })}
        action={
          <Button busy={pay.isPending || (pay.isSuccess && pay.data.booking.status === 'pending')} onClick={() => pay.mutate({ params: { path: { bookingId: booking.id } } })}>
            {denied ? t('booking.payAgain') : t('booking.payAmount', { price: rupiah(booking.price) })}
          </Button>
        }
      >
        {long ? t('booking.holdLongBody') : denied ? t('booking.deniedBody', { time: left }) : t('booking.holdBody')}
        <ErrorAlert error={pay.error} className="mt-2" />
      </Alert>
    );
  }
  if (booking.status === 'expired') {
    return (
      <Alert
        title={t('booking.expiredTitle')}
        action={
          <Button asChild variant="secondary">
            <Link to={`/p/${booking.provider_slug}/book${booking.service_id ? `?service=${booking.service_id}` : ''}`}>{t('booking.bookAgain')}</Link>
          </Button>
        }
      >
        {booking.refund ? t('booking.lateRefund', { amount: rupiah(booking.refund.amount) }) : t('booking.expiredBody')}
      </Alert>
    );
  }
  if (booking.refund) {
    const done = booking.refund.status === 'succeeded';
    return (
      <Alert tone={done ? 'success' : 'info'} title={done ? t('booking.refundDone', { amount: rupiah(booking.refund.amount) }) : t('booking.refundOpen', { amount: rupiah(booking.refund.amount) })}>
        {done ? t('booking.refundDoneBody') : booking.refund.status === 'manual_required' ? t('booking.refundManualBody') : t('booking.refundOpenBody')}
      </Alert>
    );
  }
  return null;
}

function CancelDialog({ booking, open, onClose, onDone }: { booking: Booking; open: boolean; onClose: () => void; onDone: (data: { booking: Booking }) => void }) {
  const { t } = useTranslation();
  const [reason, setReason] = useState('');
  const cancel = api.useMutation('post', '/api/bookings/{bookingId}/cancel', {
    onSuccess: (data) => {
      onDone(data as { booking: Booking });
      onClose();
      toast.success(t('booking.cancelled'));
    }
  });
  const { following } = useSeries(booking);
  const [scope, setScope] = useState<Scope>('one');
  const all = scope === 'following';
  const refund = all ? following.reduce((sum, b) => sum + b.terms.refund_amount, 0) : booking.terms.refund_amount;
  const paid = booking.payment_status === 'paid' || (all && refund > 0);
  return (
    <ConfirmDialog
      open={open}
      onClose={onClose}
      title={t('booking.cancelTitle')}
      confirm={t('booking.cancelConfirm')}
      busy={cancel.isPending}
      onConfirm={() => cancel.mutate({ params: { path: { bookingId: booking.id } }, body: { reason: reason.trim() || t('booking.noReason'), scope } })}
    >
      <ScopeChoice count={following.length} value={scope} onChange={setScope} />
      {paid ? (
        refund > 0 ? (
          <Alert tone="success" title={all ? t('series.cancelRefund', { amount: rupiah(refund) }) : t('booking.cancelRefund', { amount: rupiah(refund) })}>
            {t('booking.cancelRefundBody')}
          </Alert>
        ) : (
          <Alert tone="warning" title={t('booking.cancelNoRefund', { amount: rupiah(booking.price) })}>
            {t('booking.cancelNoRefundBody', { deadline: `${formatDeadline(booking.terms.deadline, booking.timezone)} ${booking.timezone_label}` })}
          </Alert>
        )
      ) : (
        <p>{t('booking.cancelBody')}</p>
      )}
      <Field label={t('booking.cancelReason')} optional>
        {(p) => <Textarea {...p} maxLength={500} value={reason} onChange={(e) => setReason(e.target.value)} />}
      </Field>
      <ErrorAlert error={cancel.error} />
    </ConfirmDialog>
  );
}

function RescheduleDialog({ booking, open, onClose, onDone }: { booking: Booking; open: boolean; onClose: () => void; onDone: (data: { booking: Booking }) => void }) {
  const { t } = useTranslation();
  const [date, setDate] = useState<string>();
  const [slot, setSlot] = useState<Schemas['TimeSlot']>();
  const { following } = useSeries(booking);
  const [scope, setScope] = useState<Scope>('one');
  const provider = api.useQuery('get', '/api/providers/{providerId}', { params: { path: { providerId: booking.provider_id } } }, { enabled: open });
  const move = api.useMutation('put', '/api/bookings/{bookingId}', {
    onSuccess: (data) => {
      onDone(data);
      onClose();
      toast.success(t('booking.moved'));
    },
    onError: () => {
      setSlot(undefined);
      void refreshPaths('/api/providers/{providerId}/availability');
    }
  });
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={t('booking.moveTitle')}
      description={t('booking.moveBody', { count: booking.terms.reschedules_left })}
      footer={
        <Button disabled={!slot} busy={move.isPending} onClick={() => slot && move.mutate({ params: { path: { bookingId: booking.id } }, body: { slot, scope } })}>
          {slot ? t('booking.moveConfirm', { when: `${formatDate(slot.date, 'short')} ${slot.start_time}` }) : t('booking.movePick')}
        </Button>
      }
    >
      <SeriesError error={move.error} />
      <ScopeChoice count={following.length} value={scope} onChange={setScope} />
      {provider.isPending && <Loading rows={2} />}
      {provider.error && <LoadError error={provider.error} />}
      {provider.data && (
        <SlotPicker
          providerId={booking.provider_id}
          // The appointment stays with its person. Once they have left, anyone who does the service can take it.
          staffId={provider.data.provider.staff.find((p) => p.id === booking.staff_id)?.id}
          length={{
            duration: (Date.parse(booking.ends_at) - Date.parse(booking.starts_at)) / 60_000,
            service_id: provider.data.provider.staff.some((p) => p.id === booking.staff_id) ? undefined : provider.data.provider.services.find((s) => s.id === booking.service_id)?.id
          }}
          timezone={booking.timezone}
          timezoneLabel={booking.timezone_label}
          maxAdvanceDays={provider.data.provider.rules.max_advance_days}
          date={date}
          slot={slot}
          onDate={(d) => {
            setDate(d);
            setSlot(undefined);
          }}
          onSlot={setSlot}
        />
      )}
    </Dialog>
  );
}

function ReviewForm({ booking }: { booking: Booking }) {
  const { t } = useTranslation();
  const [rating, setRating] = useState(0);
  const [comment, setComment] = useState('');
  const create = api.useMutation('post', '/api/bookings/{bookingId}/review', {
    onSuccess: () => {
      toast.success(t('review.thanks'));
      void refreshPaths('/api/bookings', '/api/providers');
    }
  });
  return (
    <form
      className="grid gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        create.mutate({ params: { path: { bookingId: booking.id } }, body: { rating, comment } });
      }}
    >
      <StarPicker label={t('review.question', { name: booking.provider_name })} value={rating} onChange={setRating} />
      <Field label={t('review.comment')} optional hint={t('review.commentHint')}>
        {(p) => <Textarea {...p} maxLength={2000} value={comment} onChange={(e) => setComment(e.target.value)} />}
      </Field>
      <ErrorAlert error={create.error} />
      <Button type="submit" className="justify-self-start" disabled={rating === 0} busy={create.isPending}>
        {t('review.send')}
      </Button>
    </form>
  );
}

export function BookingPage() {
  const { t } = useTranslation();
  const { booking, missing, isPending, error, refetch, update } = useBooking();
  const location = useLocation();
  const created = (location.state as { created?: boolean } | null)?.created;
  const [dialog, setDialog] = useState<'cancel' | 'move' | null>(null);
  usePageMeta({ title: booking ? `${booking.service_name}, ${booking.provider_name}` : t('booking.mine') });
  if (missing) return <NotFoundPage />;
  if (isPending) return <PageLoading />;
  if (!booking) {
    return (
      <main className="mx-auto max-w-3xl px-4 py-10">
        <LoadError error={error} retry={() => void refetch()} />
      </main>
    );
  }
  const { terms } = booking;
  const active = booking.status === 'pending' || booking.status === 'confirmed';
  return (
    <main className="mx-auto max-w-3xl px-4 py-8">
      <PageHeader title={booking.service_name} back={{ to: '/bookings', label: t('booking.mine') }}>
        <Link to={`/p/${booking.provider_slug}`} className="font-semibold text-brand hover:underline">
          {booking.provider_name}
        </Link>
      </PageHeader>
      <div className="grid gap-4">
        {created && booking.status === 'confirmed' && (
          <Alert tone="success" title={t('booking.confirmedTitle')}>
            {t('booking.confirmedBody')}
          </Alert>
        )}
        <PaymentPanel booking={booking} onChange={update} />
        <Card className="flex gap-5">
          <CalendarLeaf date={booking.booking_date} size="lg" className="max-sm:hidden" />
          <CalendarLeaf date={booking.booking_date} className="self-start sm:hidden" />
          <div className="grid min-w-0 flex-1 content-start gap-4">
            <div className="flex flex-wrap gap-2">
              <BookingBadge status={booking.status} offer={booking.is_offer} />
              {booking.price > 0 && <PaymentBadge status={booking.payment_status} />}
            </div>
            <Facts
              items={[
                [t('booking.time'), `${booking.start_time}–${booking.end_time} ${booking.timezone_label}`],
                [t('booking.with'), booking.staff_name],
                [t('promo.discount'), booking.discount > 0 && `${booking.promo_code}, ${rupiah(-booking.discount)}`],
                [t('booking.total'), booking.price ? rupiah(booking.price) : t('common.free')],
                [t('booking.forName'), booking.customer_name],
                [t('booking.phone'), booking.customer_phone],
                [t('booking.notes'), booking.customer_notes],
                [t('booking.number'), `#${booking.id}`],
                [t('booking.cancelReason'), booking.status === 'cancelled' && !booking.is_offer && booking.cancellation_reason],
                [t('booking.cancelledBy'), booking.cancelled_by && t(`booking.by.${booking.cancelled_by}`)]
              ]}
            />
          </div>
        </Card>
        {active && (
          <Card className="grid gap-3">
            <h2 className="text-lg font-bold">{t('booking.howToGetThere')}</h2>
            <p className="flex gap-2">
              <MapPin className="mt-0.5 size-5 shrink-0 text-ink-soft" aria-hidden />
              <a
                href={`https://www.google.com/maps/search/?api=1&query=${encodeURIComponent(`${booking.provider_name}, ${booking.address}`)}`}
                target="_blank"
                rel="noreferrer"
                className="font-semibold text-brand hover:underline"
              >
                {booking.address}
              </a>
            </p>
            {booking.provider_phone && (
              <p className="flex gap-2">
                <Phone className="mt-0.5 size-5 shrink-0 text-ink-soft" aria-hidden />
                <a href={`tel:${booking.provider_phone.replace(/[^+\d]/g, '')}`} className="font-semibold text-brand hover:underline">
                  {booking.provider_phone}
                </a>
              </p>
            )}
          </Card>
        )}
        <SeriesCard booking={booking} />
        {(terms.can_reschedule || terms.can_cancel) && !booking.is_offer && (
          <Card className="grid gap-3">
            <h2 className="text-lg font-bold">{t('booking.changeTitle')}</h2>
            <p className="text-ink-soft">
              {terms.can_reschedule || terms.refund_amount > 0
                ? t('booking.changeUntil', { deadline: `${formatDeadline(terms.deadline, booking.timezone)} ${booking.timezone_label}` })
                : t('booking.changeLate')}
            </p>
            <div className="flex flex-wrap gap-2">
              {terms.can_reschedule && (
                <Button variant="secondary" onClick={() => setDialog('move')}>
                  {t('booking.move')}
                </Button>
              )}
              {terms.can_cancel && (
                <Button variant="dangerQuiet" onClick={() => setDialog('cancel')}>
                  {t('booking.cancel')}
                </Button>
              )}
            </div>
          </Card>
        )}
        {terms.can_review && (
          <Card>
            <h2 className="mb-3 text-lg font-bold">{t('review.write')}</h2>
            <ReviewForm booking={booking} />
          </Card>
        )}
        {booking.review && (
          <section>
            <h2 className="mb-3 text-lg font-bold">{t('review.yours')}</h2>
            <ReviewItem review={booking.review} />
          </section>
        )}
        {booking.payment?.paid_at && (
          <Button asChild variant="secondary" className="justify-self-start">
            <Link to={`/bookings/${booking.id}/receipt`}>{t('booking.receipt')}</Link>
          </Button>
        )}
      </div>
      <CancelDialog booking={booking} open={dialog === 'cancel'} onClose={() => setDialog(null)} onDone={update} />
      <RescheduleDialog booking={booking} open={dialog === 'move'} onClose={() => setDialog(null)} onDone={update} />
    </main>
  );
}

const pollFor = 60_000;

/**
 * Where the payment page sends the customer. The address says nothing
 * trustworthy about the payment, so the server asks the gateway until it has
 * an answer.
 */
export function PaymentReturnPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const { bookingId, missing, update } = useBooking();
  const [slow, setSlow] = useState(false);
  usePageMeta({ title: t('booking.checkingTitle') });
  const refresh = api.useMutation('post', '/api/bookings/{bookingId}/payment/refresh', { onSuccess: update });
  const { mutateAsync } = refresh;
  useEffect(() => {
    if (!bookingId) return;
    let stopped = false;
    const started = Date.now();
    const check = async () => {
      while (!stopped) {
        try {
          const { booking } = await mutateAsync({ params: { path: { bookingId } } });
          // Anything but an undecided payment has its place on the booking page.
          if (booking.status !== 'pending' || booking.payment?.status === 'failed') {
            if (!stopped) void navigate(`/bookings/${bookingId}`, { replace: true, state: { created: booking.status === 'confirmed' } });
            return;
          }
        } catch {
          // Shown below; the next round may succeed.
        }
        if (Date.now() - started > pollFor) {
          if (!stopped) setSlow(true);
          return;
        }
        await new Promise((resolve) => setTimeout(resolve, 3000));
      }
    };
    void check();
    return () => {
      stopped = true;
    };
  }, [bookingId, mutateAsync, navigate]);
  if (missing) return <NotFoundPage />;
  return (
    <main className="mx-auto grid max-w-xl gap-6 px-4 py-16">
      <h1 className="text-3xl font-extrabold tracking-tight">{slow ? t('booking.waitingTitle') : t('booking.checkingTitle')}</h1>
      <p className="text-ink-soft">{slow ? t('booking.waitingBody') : t('booking.checkingBody')}</p>
      {!slow && <PageLoading />}
      <ErrorAlert error={refresh.error} />
      <Button asChild variant="secondary" className="justify-self-start">
        <Link to={`/bookings/${bookingId}`}>{t('booking.open')}</Link>
      </Button>
    </main>
  );
}

export function ReceiptPage() {
  const { t } = useTranslation();
  const { booking, missing, isPending, error } = useBooking();
  const account = useSession((s) => s.account);
  usePageMeta({ title: t('booking.receipt') });
  if (missing) return <NotFoundPage />;
  if (isPending) return <PageLoading />;
  if (!booking) return <LoadError error={error} />;
  if (!booking.payment?.paid_at) return <NotFoundPage />;
  return (
    <main className="mx-auto max-w-2xl px-4 py-8">
      <div className="no-print">
        <PageHeader
          title={t('booking.receipt')}
          back={{ to: `/bookings/${booking.id}`, label: t('booking.open') }}
          action={
            <Button variant="secondary" onClick={() => window.print()}>
              <Printer aria-hidden />
              {t('booking.print')}
            </Button>
          }
        />
      </div>
      <Card className="grid gap-6">
        <div className="flex justify-between gap-4">
          <p className="text-xl font-extrabold">Temu.in</p>
          <p className="text-right break-all">
            <span className="block text-sm text-ink-soft">{t('booking.orderNumber')}</span>
            {booking.payment.order_id}
          </p>
        </div>
        <Facts
          items={[
            [t('booking.paidAt'), formatInstant(booking.payment.paid_at)],
            [t('booking.paidBy'), [booking.customer_name, account?.email].filter(Boolean).join(', ')],
            [t('booking.provider'), `${booking.provider_name}, ${booking.address}`],
            [t('booking.service'), [booking.service_name, booking.staff_name].filter(Boolean).join(' · ')],
            [t('booking.when'), `${formatDate(booking.booking_date, 'full')}, ${booking.start_time}–${booking.end_time} ${booking.timezone_label}`],
            [t('booking.number'), `#${booking.id}`]
          ]}
        />
        <table className="w-full border-t">
          <tbody>
            <tr className="border-b">
              <th scope="row" className="py-3 text-left font-medium">
                {booking.service_name}
              </th>
              <td className="py-3 text-right tabular-nums">{rupiah(booking.payment.amount)}</td>
            </tr>
            {booking.refund && (
              <tr className="border-b">
                <th scope="row" className="py-3 text-left font-medium">
                  {booking.refund.status === 'succeeded' ? t('booking.refunded') : t('booking.refundRunning')}
                </th>
                <td className="py-3 text-right tabular-nums">{rupiah(-booking.refund.amount)}</td>
              </tr>
            )}
            <tr className="text-lg font-bold">
              <th scope="row" className="py-3 text-left">
                {t('booking.totalPaid')}
              </th>
              <td className="py-3 text-right tabular-nums">{rupiah(booking.payment.amount - (booking.refund?.amount ?? 0))}</td>
            </tr>
          </tbody>
        </table>
      </Card>
    </main>
  );
}
