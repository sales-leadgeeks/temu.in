import { useTranslation } from 'react-i18next';
import type { Schemas } from '@/api/client';
import { Badge, type BadgeTone } from '@/components/ui/layout';

const bookingTones: Record<Schemas['BookingStatus'], BadgeTone> = { pending: 'wait', confirmed: 'good', completed: 'brand', cancelled: 'neutral', expired: 'neutral', no_show: 'bad' };

export function BookingBadge({ status, offer }: { status: Schemas['BookingStatus']; offer?: boolean }) {
  const { t } = useTranslation();
  if (offer && status === 'pending') return <Badge tone="good">{t('waitlist.offerBadge')}</Badge>;
  return <Badge tone={bookingTones[status]}>{t(`booking.status.${status}`)}</Badge>;
}

const paymentTones: Record<Schemas['BookingPaymentStatus'], BadgeTone> = { unpaid: 'wait', pending: 'wait', paid: 'good', failed: 'bad', not_required: 'neutral', refund_pending: 'wait', refunded: 'neutral' };

export function PaymentBadge({ status }: { status: Schemas['BookingPaymentStatus'] }) {
  const { t } = useTranslation();
  return <Badge tone={paymentTones[status]}>{t(`booking.payment.${status}`)}</Badge>;
}
