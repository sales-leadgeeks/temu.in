import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useLocation, useNavigate, useParams, useSearchParams, useViewTransitionState } from 'react-router';
import { toast } from 'sonner';
import { api, type Schemas } from '@/api/client';
import { ApiError } from '@/api/errors';
import { NotFoundPage } from '@/app/status-pages';
import { DateCell, DateTimeCells } from '@/components/date-block';
import { Nota, NotaLine, NotaLines, Stamp } from '@/components/nota';
import { StarPicker } from '@/components/rating';
import { Button } from '@/components/ui/button';
import { ConfirmDialog, Dialog } from '@/components/ui/dialog';
import { Alert, EmptyState, ErrorAlert, Loading, LoadError, PageLoading } from '@/components/ui/feedback';
import { Field, Textarea } from '@/components/ui/form';
import { Detail, PageHeader, Pagination, Section, Tabs } from '@/components/ui/layout';
import { ReviewItem } from '@/features/review/review-list';
import { cn } from '@/lib/cn';
import { formatDate, formatDeadline, formatInstant, rupiah } from '@/lib/format';
import { usePageMeta } from '@/lib/page';
import { queryClient, refreshPaths } from '@/lib/query';
import { useSession } from '@/lib/session';
import { openPayment } from './payment';
import { PriceLines } from './price-lines';
import { type Scope, ScopeChoice, SeriesCard, SeriesError, useSeries } from './series';
import { SlotPicker } from './slot-picker';
import { availabilityPath } from './use-live-availability';
import { BookingBadge, PaymentBadge } from './status';
import { useCountdown } from './use-countdown';
import { WaitlistTab } from './waitlist';

type Booking = Schemas['CustomerBooking'];

function BookingRow({ booking }: { booking: Booking }) {
  const { t } = useTranslation();
  const address = `/bookings/${booking.id}`;
  // The row becomes the nota of the next page, and the nota becomes the row again.
  const travelling = useViewTransitionState(address);
  return (
    <article className="group relative flex items-start gap-4 border-b py-4 transition-colors duration-(--t-tap) hover:bg-tint sm:gap-6" style={travelling ? { viewTransitionName: 'nota' } : undefined}>
      <DateCell date={booking.booking_date} time={booking.start_time} />
      <div className="flex min-w-0 flex-1 items-start justify-between gap-x-6 gap-y-1.5 max-sm:flex-col">
        <div className="min-w-0">
          <h2 className="type-name">
            <Link to={address} viewTransition className="group-hover:text-pen after:absolute after:inset-0">
              {booking.service_name}
            </Link>
          </h2>
          <p>{booking.provider_name}</p>
          {booking.status === 'pending' && !booking.is_offer && booking.expires_at && (
            <p className="mt-1">
              <span className="bg-mark box-decoration-clone px-1.5 py-0.5 -mx-1.5 text-ink">{t('booking.payNow', { deadline: `${formatDeadline(booking.expires_at, booking.timezone)} ${booking.timezone_label}` })}</span>
            </p>
          )}
          {booking.terms.can_review && <p className="font-medium text-pen">{t('review.write')}</p>}
        </div>
        <div className="flex flex-wrap items-start gap-x-5 gap-y-1 sm:w-56 sm:flex-col">
          {/* Confirmed is what everybody expects here, and what is unpaid has said so already. */}
          {booking.status !== 'confirmed' && (booking.status !== 'pending' || booking.is_offer) && <BookingBadge plain mine status={booking.status} offer={booking.is_offer} />}
          {(booking.payment_status === 'refund_pending' || booking.payment_status === 'refunded') && <PaymentBadge plain status={booking.payment_status} />}
        </div>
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
    <main className="sheet max-w-[58rem] pt-8 sm:pt-12">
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
        {!waitlist && isPending && <Loading className="h-28" />}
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
        <ul className={cn(!waitlist && data?.bookings.length && 'border-t-2 border-print')}>
          {(waitlist ? [] : (data?.bookings ?? [])).map((b) => (
            <li key={b.id}>
              <BookingRow booking={b} />
            </li>
          ))}
        </ul>
        {!waitlist && data && <Pagination meta={data.pagination} onPage={(p) => setParams({ scope, page: String(p) })} />}
      </Tabs>
    </main>
  );
}

function listed(bookingId: number): { booking: Booking } | undefined {
  for (const [, data] of queryClient.getQueriesData<{ bookings?: Booking[] }>({ queryKey: ['get', '/api/bookings'] })) {
    const booking = data?.bookings?.find((b) => b.id === bookingId);
    if (booking) return { booking };
  }
  return undefined;
}

function useBooking() {
  const { id = '' } = useParams();
  const bookingId = /^\d+$/.test(id) ? Number(id) : 0;
  const init = { params: { path: { bookingId } } };
  const query = api.useQuery('get', '/api/bookings/{bookingId}', init, {
    enabled: bookingId > 0,
    // Coming from the list, the booking is known already.
    placeholderData: () => listed(bookingId),
    refetchInterval: (q) => (q.state.data?.booking.status === 'pending' ? 10_000 : false)
  });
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
      tone="warning"
      title={t('waitlist.offerTitle', { deadline: `${formatDeadline(booking.expires_at!, booking.timezone)} ${booking.timezone_label}` })}
      action={
        <div className="flex flex-wrap items-center gap-x-5 gap-y-2">
          <Button busy={claim.isPending || claim.isSuccess} onClick={() => claim.mutate({ params: { path } })}>
            {booking.price ? t('waitlist.takeAndPay', { price: rupiah(booking.price) }) : t('waitlist.take')}
          </Button>
          <Button variant="quiet" busy={decline.isPending} onClick={() => decline.mutate({ params: { path }, body: { reason: 'waitlist' } })}>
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
    const denied = booking.payment_status === 'failed';
    // A later appointment of a series is held for days or weeks.
    const long = seconds > 2 * 3600;
    const deadline = booking.expires_at && `${formatDeadline(booking.expires_at, booking.timezone)} ${booking.timezone_label}`;
    return (
      <Alert
        tone={denied ? 'error' : 'warning'}
        silent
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
      void refreshPaths(availabilityPath);
    }
  });
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={t('booking.moveTitle')}
      description={`${t('booking.moveBody', { count: booking.terms.reschedules_left })} ${t('booking.moveNow', { when: `${formatDate(booking.booking_date, 'full')}, ${booking.start_time}` })}`}
      footer={
        <Button disabled={!slot} busy={move.isPending} onClick={() => slot && move.mutate({ params: { path: { bookingId: booking.id } }, body: { slot, scope } })}>
          {slot ? t('booking.moveConfirm', { when: `${formatDate(slot.date, 'short')} ${slot.start_time}` }) : t('booking.movePick')}
        </Button>
      }
    >
      <SeriesError error={move.error} />
      <ScopeChoice
        count={following.length}
        value={scope}
        onChange={(s) => {
          setScope(s);
          setSlot(undefined);
        }}
      />
      {provider.isPending && <Loading rows={2} />}
      {provider.error && <LoadError error={provider.error} />}
      {provider.data && (
        <SlotPicker
          providerId={booking.provider_id}
          purpose={{ bookingId: booking.id, scope }}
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
  useEffect(() => {
    // The moment is over: reloading or coming back shows the booking as it is.
    if (created) window.history.replaceState({ ...(window.history.state as object | null), usr: null }, '');
  }, [created]);
  const [dialog, setDialog] = useState<'cancel' | 'move' | null>(null);
  usePageMeta({ title: booking ? `${booking.service_name}, ${booking.provider_name}` : t('booking.mine') });
  if (missing) return <NotFoundPage />;
  if (isPending) return <PageLoading />;
  if (!booking) {
    return (
      <main className="sheet pt-10">
        <LoadError error={error} retry={() => void refetch()} />
      </main>
    );
  }
  const { terms } = booking;
  const active = booking.status === 'pending' || booking.status === 'confirmed';
  const certain = created === true && booking.status === 'confirmed';
  return (
    <main className="sheet max-w-[66rem] pt-8 sm:pt-12">
      <PageHeader title={booking.service_name} back={{ to: '/bookings', label: t('booking.mine') }} />
      <div className="grid gap-10">
        {certain && (
          <Alert tone="success" title={t('booking.confirmedTitle')}>
            {t('nota.theirs', { name: booking.provider_name })} {t('booking.confirmedBody')}
          </Alert>
        )}
        {(booking.status !== 'confirmed' || booking.refund) && <PaymentPanel booking={booking} onChange={update} />}
        <div className="grid items-start gap-x-16 gap-y-12 lg:grid-cols-[1.25fr_1fr]">
          <BookingNota booking={booking} signing={certain} />
          <div className="grid gap-12">
            {active && (
              <Detail title={t('booking.howToGetThere')}>
                <p>
                  <a
                    href={`https://www.google.com/maps/search/?api=1&query=${encodeURIComponent(`${booking.provider_name}, ${booking.address}`)}`}
                    target="_blank"
                    rel="noreferrer"
                    className="link block w-fit py-1"
                  >
                    {booking.address}
                  </a>
                  {booking.provider_phone && (
                    <a href={`tel:${booking.provider_phone.replace(/[^+\d]/g, '')}`} className="link block w-fit py-1">
                      {booking.provider_phone}
                    </a>
                  )}
                </p>
              </Detail>
            )}
            {(terms.can_reschedule || terms.can_cancel) && !booking.is_offer && (
              <Section title={t('booking.changeTitle')}>
                <p>
                  {booking.status === 'pending'
                    ? t('booking.unpaidChange')
                    : terms.can_reschedule || terms.refund_amount > 0
                      ? t('booking.changeUntil', { deadline: `${formatDeadline(terms.deadline, booking.timezone)} ${booking.timezone_label}` })
                      : t('booking.changeLate')}
                </p>
                <div className="flex flex-wrap items-center gap-x-6 gap-y-2">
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
              </Section>
            )}
            {terms.can_review && (
              <Section title={t('review.write')}>
                <ReviewForm booking={booking} />
              </Section>
            )}
            {booking.review && (
              <Section title={t('review.yours')}>
                <div className="-mt-4">
                  <ReviewItem review={booking.review} />
                </div>
              </Section>
            )}
          </div>
          <SeriesCard booking={booking} />
        </div>
      </div>
      <CancelDialog booking={booking} open={dialog === 'cancel'} onClose={() => setDialog(null)} onDone={update} />
      <RescheduleDialog booking={booking} open={dialog === 'move'} onClose={() => setDialog(null)} onDone={update} />
    </main>
  );
}

/** What is stamped on it: only that it holds. Everything else is said in words. */
function stampOf(booking: Booking) {
  if (booking.status === 'confirmed') return booking.payment_status === 'paid' ? 'paid' : 'booked';
  return booking.status === 'completed' ? 'done' : null;
}

/** The customer's copy. The pink one under it is at the business. */
function BookingNota({ booking, signing }: { booking: Booking; signing: boolean }) {
  const { t } = useTranslation();
  const stamp = stampOf(booking);
  // The business has its copy as soon as the booking holds.
  const active = booking.status === 'confirmed' || booking.status === 'completed';
  return (
    <Nota
      title={
        <Link to={`/p/${booking.provider_slug}`} viewTransition className="hover:text-pen hover:underline">
          {booking.provider_name}
        </Link>
      }
      id={booking.id}
      travels="nota"
      copies={active ? 1 : 0}
      signing={signing}
      footer={
        booking.payment?.paid_at && (
          <Link to={`/bookings/${booking.id}/receipt`} viewTransition className="link inline-block py-1">
            {t('booking.receipt')}
          </Link>
        )
      }
    >
      <DateTimeCells date={booking.booking_date} start={booking.start_time} end={booking.end_time} zone={booking.timezone_label} label={t('booking.time')} stamp={stamp && <Stamp text={t(`nota.stamp.${stamp}`)} />} />
      <NotaLines>
        <NotaLine
          label={t('nota.state')}
          value={
            <span className="flex flex-wrap gap-x-5 gap-y-1">
              <BookingBadge mine status={booking.status} offer={booking.is_offer} />
              {/* While it waits for the payment, both would say the same, unless one was declined. */}
              {booking.price > 0 && (booking.status !== 'pending' || booking.payment_status === 'failed') && <PaymentBadge status={booking.payment_status} />}
            </span>
          }
        />
        {booking.staff_name && <NotaLine label={t('booking.with')} value={booking.staff_name} />}
        <NotaLine label={t('booking.forName')} value={booking.customer_name} note={booking.customer_phone} />
        {booking.customer_notes && <NotaLine label={t('booking.notes')} value={booking.customer_notes} />}
        {booking.status === 'cancelled' && !booking.is_offer && (
          <NotaLine label={t('booking.cancelReason')} value={booking.cancellation_reason} note={booking.cancelled_by && t('nota.cancelledBy', { who: t(`booking.by.${booking.cancelled_by}`) })} />
        )}
        <PriceLines price={booking.price} discount={booking.discount} code={booking.promo_code} />
      </NotaLines>
    </Nota>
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
    <main className="sheet max-w-[40rem] pt-10 sm:pt-16">
      <Nota
        heading="h1"
        title={slow ? t('booking.waitingTitle') : t('booking.checkingTitle')}
        footer={
          <Link to={`/bookings/${bookingId}`} className="link inline-block py-1">
            {t('booking.open')}
          </Link>
        }
      >
        <div role="status" className={cn('px-4 py-6 text-lg sm:px-5', !slow && 'running text-pen')}>
          <p className="text-ink">{slow ? t('booking.waitingBody') : t('booking.checkingBody')}</p>
        </div>
      </Nota>
      <ErrorAlert error={refresh.error} className="mt-6" />
    </main>
  );
}

export function ReceiptPage() {
  const { t } = useTranslation();
  const { booking, missing, isPending, error, refetch } = useBooking();
  const account = useSession((s) => s.account);
  usePageMeta({ title: t('booking.receipt') });
  if (missing) return <NotFoundPage />;
  if (isPending) return <PageLoading />;
  if (!booking) {
    return (
      <main className="sheet pt-10">
        <LoadError error={error} retry={() => void refetch()} />
      </main>
    );
  }
  if (!booking.payment?.paid_at) return <NotFoundPage />;
  return (
    <main className="sheet max-w-[46rem] pt-8 sm:pt-12">
      <div className="no-print">
        <PageHeader
          title={t('booking.receipt')}
          back={{ to: `/bookings/${booking.id}`, label: t('booking.open') }}
          action={
            <Button variant="secondary" onClick={() => window.print()}>
              {t('booking.print')}
            </Button>
          }
        />
      </div>
      <Nota title="Temu.in" copies={0} id={booking.id}>
        <NotaLines className="[&_dd]:text-ink">
          <NotaLine label={t('booking.orderNumber')} value={<span className="break-all">{booking.payment.order_id}</span>} />
          <NotaLine label={t('booking.paidAt')} value={formatInstant(booking.payment.paid_at)} />
          <NotaLine label={t('booking.paidBy')} value={booking.customer_name} note={account?.email} />
          <NotaLine label={t('booking.provider')} value={booking.provider_name} note={booking.address} />
          <NotaLine label={t('booking.time')} value={`${formatDate(booking.booking_date, 'full')}, ${booking.start_time}–${booking.end_time} ${booking.timezone_label}`} />
        </NotaLines>
        <table className="w-full border-t-2 border-print">
          <tbody>
            <tr className="border-b">
              <th scope="row" className="px-4 py-3 text-left font-medium sm:px-5">
                {[booking.service_name, booking.staff_name].filter(Boolean).join(', ')}
              </th>
              <td className="type-figure px-4 py-3 text-right text-lg sm:px-5">{rupiah(booking.payment.amount + booking.discount)}</td>
            </tr>
            {booking.discount > 0 && (
              <tr className="border-b">
                <th scope="row" className="px-4 py-3 text-left font-medium sm:px-5">
                  {[t('promo.discount'), booking.promo_code].filter(Boolean).join(' ')}
                </th>
                <td className="type-figure px-4 py-3 text-right text-lg sm:px-5">{rupiah(-booking.discount)}</td>
              </tr>
            )}
            {booking.refund && (
              <tr className="border-b">
                <th scope="row" className="px-4 py-3 text-left font-medium sm:px-5">
                  {booking.refund.status === 'succeeded' ? t('booking.refunded') : t('booking.refundRunning')}
                </th>
                <td className="type-figure px-4 py-3 text-right text-lg sm:px-5">{rupiah(-booking.refund.amount)}</td>
              </tr>
            )}
            <tr className="border-t-2 border-print">
              <th scope="row" className="type-label px-4 py-3 text-left sm:px-5">
                {t('booking.totalPaid')}
              </th>
              <td className="type-figure px-4 py-3 text-right text-[1.625rem] sm:px-5">{rupiah(booking.payment.amount - (booking.refund?.amount ?? 0))}</td>
            </tr>
          </tbody>
        </table>
      </Nota>
    </main>
  );
}
