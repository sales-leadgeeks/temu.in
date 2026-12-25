import { useTranslation } from 'react-i18next';
import type { Schemas } from '@/api/client';
import { Status, type Tone } from '@/components/ui/mark';

interface Props {
  /** The reader is the customer, who has to pay or to take the offer. */
  mine?: boolean;
  /** In a list. */
  plain?: boolean;
}

const bookingTones: Record<Schemas['BookingStatus'], Tone> = { pending: 'open', confirmed: 'good', completed: 'good', cancelled: 'neutral', expired: 'neutral', no_show: 'bad' };

export function BookingBadge({ status, offer, mine, plain }: Props & { status: Schemas['BookingStatus']; offer?: boolean }) {
  const { t } = useTranslation();
  const tone = status === 'pending' && mine ? 'wait' : bookingTones[status];
  return (
    <Status tone={tone} plain={plain}>
      {offer && status === 'pending' ? t('waitlist.offerBadge') : t(`booking.status.${status}`)}
    </Status>
  );
}

const paymentTones: Record<Schemas['BookingPaymentStatus'], Tone> = { unpaid: 'open', pending: 'open', paid: 'good', failed: 'bad', not_required: 'neutral', refund_pending: 'open', refunded: 'neutral' };

export function PaymentBadge({ status, plain }: Props & { status: Schemas['BookingPaymentStatus'] }) {
  const { t } = useTranslation();
  return (
    <Status tone={paymentTones[status]} plain={plain}>
      {t(`booking.payment.${status}`)}
    </Status>
  );
}
