import { useTranslation } from 'react-i18next';
import { api } from '@/api/client';
import { Nota, NotaLine, NotaLines } from '@/components/nota';
import { loadDraft } from '@/features/booking/draft';
import { formatDate, rupiah } from '@/lib/format';

/** The booking somebody was making when they were asked to sign in. It is still there afterwards. */
export function Started({ slug, search }: { slug: string; search: string }) {
  const { t } = useTranslation();
  const { data } = api.useQuery('get', '/api/providers/{providerId}', { params: { path: { providerId: slug } } }, { staleTime: 300_000 });
  const choice = new URLSearchParams(search);
  const service = data?.provider.services.find((s) => s.id === choice.get('service'));
  if (!data || !service) return null;
  const date = choice.get('date') ?? '';
  const when = /^\d{4}-\d{2}-\d{2}$/.test(date) ? [formatDate(date, 'short'), choice.get('time')?.replace('-', '–')].filter(Boolean).join('\n') : undefined;
  const { name } = loadDraft(data.provider.id);
  return (
    <Nota title={data.provider.business_name}>
      <NotaLines>
        <NotaLine label={t('booking.service')} value={service.name} />
        {when && <NotaLine label={t('booking.time')} value={`${when} ${data.provider.timezone_label}`} />}
        {name && <NotaLine label={t('booking.forName')} value={name} />}
        <NotaLine total label={t('booking.total')} value={service.price ? rupiah(service.price) : t('common.free')} />
      </NotaLines>
    </Nota>
  );
}
