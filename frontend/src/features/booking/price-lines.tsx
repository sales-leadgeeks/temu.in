import { useTranslation } from 'react-i18next';
import { NotaLine } from '@/components/nota';
import { rupiah } from '@/lib/format';

/** What it costs. With a discount all three numbers are there, so that they can be added up. */
export function PriceLines({ price, discount = 0, code, className }: { /** After the discount; nothing while no service is chosen. */ price?: number; discount?: number; code?: string; className?: string }) {
  const { t } = useTranslation();
  const amount = price === undefined ? undefined : price ? rupiah(price) : t('common.free');
  if (!discount || price === undefined) return <NotaLine total label={t('booking.total')} value={amount} className={className} />;
  return (
    <>
      <NotaLine label={t('booking.total')} value={rupiah(price + discount)} />
      <NotaLine label={t('promo.discount')} value={rupiah(-discount)} note={code} />
      <NotaLine total label={t('booking.totalPaid')} value={amount} />
    </>
  );
}
