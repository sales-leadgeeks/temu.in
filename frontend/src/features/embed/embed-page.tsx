import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useParams } from 'react-router';
import { api, type Schemas } from '@/api/client';
import { Button } from '@/components/ui/button';
import { Alert, PageLoading } from '@/components/ui/feedback';
import { ServiceChoice } from '@/features/booking/service-choice';
import { PersonPicker } from '@/features/booking/person-picker';
import { SlotPicker } from '@/features/booking/slot-picker';
import { formatDate, rupiah } from '@/lib/format';
import { usePageMeta } from '@/lib/page';
import { useDuration } from '@/lib/duration';

/**
 * The booking widget for a provider's own website. It shows services and free
 * times. The booking itself happens on Temu.in in a new tab: a page inside
 * another website must not ask for a password or a payment.
 */
export function EmbedPage() {
  const { t } = useTranslation();
  const { slug = '' } = useParams();
  const { data, error, isPending } = api.useQuery('get', '/api/providers/{providerId}', { params: { path: { providerId: slug } } });
  usePageMeta({ title: t('embed.title', { name: data?.provider.business_name ?? 'Temu.in' }) });
  if (isPending) return <PageLoading />;
  if (error) return <EmbedMissing />;
  return (
    <main className="p-4 sm:p-5">
      <Widget provider={data.provider} />
      <By />
    </main>
  );
}

/** Any other address below /embed/. It must not lead to the rest of the app, which would then run inside the other website. */
export function EmbedMissing() {
  const { t } = useTranslation();
  return (
    <main className="p-4 sm:p-5">
      <Alert tone="info">{t('embed.missing')}</Alert>
      <By />
    </main>
  );
}

function By() {
  const { t } = useTranslation();
  return (
    <p className="mt-8 border-t-3 border-double border-print pt-3">
      <a href="/" target="_blank" rel="noopener" className="link">
        {t('embed.by')}
      </a>
    </p>
  );
}

function Widget({ provider }: { provider: Schemas['ProviderPage'] }) {
  const { t } = useTranslation();
  const duration = useDuration();
  const [serviceId, setServiceId] = useState(provider.services.length === 1 ? provider.services[0].id : '');
  const [staffId, setStaffId] = useState('');
  const [date, setDate] = useState<string>();
  const [slot, setSlot] = useState<Schemas['TimeSlot']>();
  const service = provider.services.find((s) => s.id === serviceId);
  const people = provider.staff.filter((p) => service && p.service_ids.includes(service.id));
  const choose = (id: string) => {
    setServiceId(id);
    setStaffId('');
    setSlot(undefined);
  };
  if (!service) {
    return (
      <>
        <h1 className="type-heading mb-5 border-b-2 border-print pb-2.5">{t('embed.title', { name: provider.business_name })}</h1>
        <ServiceChoice label={t('embed.choose')} services={provider.services} onChoose={choose} />
      </>
    );
  }
  const query = new URLSearchParams({ service: service.id });
  if (staffId) query.set('with', staffId);
  if (slot) {
    query.set('date', slot.date);
    query.set('time', `${slot.start_time}-${slot.end_time}`);
  }
  return (
    <>
      <div className="mb-6 flex flex-wrap items-start justify-between gap-x-6 gap-y-1 border-b-2 border-print pb-2.5">
        <div>
          <h1 className="type-heading">{service.name}</h1>
          <p>{[provider.business_name, duration(service.duration), service.price ? rupiah(service.price) : t('common.free')].join(', ')}</p>
        </div>
        {provider.services.length > 1 && (
          <Button variant="quiet" size="sm" onClick={() => choose('')}>
            {t('embed.change')}
          </Button>
        )}
      </div>
      {people.length > 1 && (
        <PersonPicker
          people={people}
          value={staffId}
          onChange={(id) => {
            setStaffId(id);
            setSlot(undefined);
          }}
        />
      )}
      <SlotPicker
        key={`${service.id} ${staffId}`}
        providerId={provider.id}
        purpose={{ serviceId: service.id, staffId: staffId || undefined }}
        timezone={provider.timezone}
        timezoneLabel={provider.timezone_label}
        maxAdvanceDays={provider.rules.max_advance_days}
        date={date}
        slot={slot}
        onDate={(d) => {
          setDate(d);
          setSlot(undefined);
        }}
        onSlot={setSlot}
      />
      {slot && (
        <div className="arrives sticky bottom-0 mt-6 grid gap-1 border-t-2 border-print bg-ground py-4">
          <Button asChild size="lg">
            <a href={`/p/${provider.slug}/book?${query}`} target="_blank" rel="noopener">
              {`${t('embed.continue')}: ${formatDate(slot.date, 'short')} ${slot.start_time}`}
            </a>
          </Button>
          <p className="text-[0.9375rem] text-soft">{t('embed.newTab')}</p>
        </div>
      )}
    </>
  );
}
