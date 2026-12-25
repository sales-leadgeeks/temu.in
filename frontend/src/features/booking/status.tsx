import { useTranslation } from 'react-i18next';
import type { Schemas } from '@/api/client';
import { Status, type Tone } from '@/components/ui/mark';

const bookingTones: Record<Schemas['BookingStatus'], Tone> = { pending: 'wait', confirmed: 'good', completed: 'brand', cancelled: 'neutral', expired: 'neutral', no_show: 'bad' };

export function BookingBadge({ status, offer }: { status: Schemas['BookingStatus']; offer?: boolean }) {
  const { t } = useTranslation();
  if (offer && status === 'pending') return <Status tone="good">{t('waitlist.offerBadge')}</Status>;
  return <Status tone={bookingTones[status]}>{t(`booking.status.${status}`)}</Status>;
}

const paymentTones: Record<Schemas['BookingPaymentStatus'], Tone> = { unpaid: 'wait', pending: 'wait', paid: 'good', failed: 'bad', not_required: 'neutral', refund_pending: 'wait', refunded: 'neutral' };

export function PaymentBadge({ status }: { status: Schemas['BookingPaymentStatus'] }) {
  const { t } = useTranslation();
  return <Status tone={paymentTones[status]}>{t(`booking.payment.${status}`)}</Status>;
}
