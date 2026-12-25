import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useParams } from 'react-router';
import { api, type Schemas } from '@/api/client';
import { Button } from '@/components/ui/button';
import { Alert, PageLoading } from '@/components/ui/feedback';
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
    <main className="mx-auto max-w-3xl p-4">
      <Widget provider={data.provider} />
      <By />
    </main>
  );
}

/** Any other address below /embed/. It must not lead to the rest of the app, which would then run inside the other website. */
export function EmbedMissing() {
  const { t } = useTranslation();
  return (
    <main className="mx-auto max-w-3xl p-4">
      <Alert tone="info">{t('embed.missing')}</Alert>
      <By />
    </main>
  );
}

function By() {
  const { t } = useTranslation();
  return (
      <p className="mt-6 text-sm text-ink-soft">
        <a href="/" target="_blank" rel="noopener" className="font-semibold text-brand hover:underline">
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
        <h1 className="mb-4 text-xl font-bold">{t('embed.title', { name: provider.business_name })}</h1>
        <ul className="grid gap-2" aria-label={t('embed.choose')}>
          {provider.services.map((s) => (
            <li key={s.id}>
              <button type="button" onClick={() => choose(s.id)} className="grid w-full gap-x-4 rounded-xl border border-line-strong bg-surface p-4 text-left hover:border-brand hover:bg-brand-soft sm:grid-cols-[1fr_auto]">
                <span className="font-bold">{s.name}</span>
                <span className="font-semibold sm:text-right">{s.price ? rupiah(s.price) : t('common.free')}</span>
                <span className="text-sm text-ink-soft">{duration(s.duration)}</span>
              </button>
            </li>
          ))}
        </ul>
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
      <div className="mb-5 flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="text-xl font-bold">{service.name}</h1>
          <p className="text-ink-soft">{`${provider.business_name} · ${duration(service.duration)} · ${service.price ? rupiah(service.price) : t('common.free')}`}</p>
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
        <div className="sticky bottom-0 mt-6 grid gap-1 border-t bg-ground py-4">
          <Button asChild size="lg">
            <a href={`/p/${provider.slug}/book?${query}`} target="_blank" rel="noopener">
              {`${t('embed.continue')}: ${formatDate(slot.date, 'short')} ${slot.start_time}`}
            </a>
          </Button>
          <p className="text-center text-sm text-ink-soft">{t('embed.newTab')}</p>
        </div>
      )}
    </>
  );
}
