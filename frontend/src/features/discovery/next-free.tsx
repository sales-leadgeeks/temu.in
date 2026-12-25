import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { http, type Schemas } from '@/api/client';
import { Nota, NotaLine, NotaLines } from '@/components/nota';
import { Button } from '@/components/ui/button';
import { choice, ChoiceRow, Select } from '@/components/ui/form';
import { availabilityPath } from '@/features/booking/use-live-availability';
import { useDuration } from '@/lib/duration';
import { addDays, formatDate, rupiah, today } from '@/lib/format';

type Provider = Schemas['ProviderPage'];
type Slot = Schemas['TimeSlot'];

/** The first free times of a service: up to `count` on the first day that has any, within two weeks. */
function useNextFree(provider: Provider, service: Schemas['Service'] | undefined, count: number) {
  const from = today(provider.timezone);
  const to = addDays(from, Math.min(13, provider.rules.max_advance_days));
  return useQuery({
    queryKey: ['get', availabilityPath, 'next', provider.id, service?.id, from],
    enabled: service !== undefined,
    staleTime: 60_000,
    queryFn: async (): Promise<Slot[]> => {
      const path = { providerId: provider.id };
      const days = await http.GET('/api/providers/{providerId}/availability/days', { params: { path, query: { from, to, service_id: service!.id } } });
      const first = days.data?.days.find((d) => d.free_slots > 0);
      if (!first) return [];
      const slots = await http.GET('/api/providers/{providerId}/availability', { params: { path, query: { date: first.date, service_id: service!.id } } });
      const free = slots.data?.slots ?? [];
      // Spread over the day, so that three choices are three different choices.
      const step = Math.max(1, Math.floor(free.length / count));
      return Array.from({ length: Math.min(count, free.length) }, (_, i) => free[i * step]);
    }
  });
}

const bookingAddress = (provider: Provider, service: Schemas['Service'], slot?: Slot) =>
  `/p/${provider.slug}/book?${new URLSearchParams({ service: service.id, ...(slot && { date: slot.date, time: `${slot.start_time}-${slot.end_time}` }) })}`;

/** The front page: a real business with a real free time, on the form it becomes. */
export function NextFreeNota({ provider }: { provider: Provider }) {
  const { t } = useTranslation();
  const duration = useDuration();
  const service = provider.services[0];
  const { data } = useNextFree(provider, service, 1);
  const slot = data?.[0];
  if (!service) return null;
  const full = data?.length === 0;
  return (
    <Nota
      title={
        <Link to={`/p/${provider.slug}`} viewTransition className="hover:text-pen hover:underline">
          {t('home.nextFreeAt', { name: provider.business_name })}
        </Link>
      }
      copies={2}
      footer={
        data ? (
          <Button asChild size="lg" className="w-full">
            <Link to={bookingAddress(provider, service, slot)} viewTransition>
              {full ? t('discovery.chooseTime') : t('home.bookThis')}
            </Link>
          </Button>
        ) : (
          <div className="h-13" />
        )
      }
    >
      <NotaLines>
        <NotaLine label={t('booking.service')} value={service.name} note={duration(service.duration)} />
        <NotaLine label={t('booking.time')} value={slot ? `${formatDate(slot.date, 'day')}\n${slot.start_time} ${provider.timezone_label}` : full ? t('discovery.noneSoon') : ''} className="min-h-18" />
        <NotaLine label={t('booking.forName')} />
        <NotaLine total label={t('booking.total')} value={service.price ? rupiah(service.price) : t('common.free')} />
      </NotaLines>
    </Nota>
  );
}

/** Beside the price list: choose a service, take one of the next times, or go and look for another. */
export function QuickBooking({ provider }: { provider: Provider }) {
  const { t } = useTranslation();
  const duration = useDuration();
  const [serviceId, setServiceId] = useState(provider.services[0].id);
  const [chosen, setChosen] = useState<Slot>();
  const service = provider.services.find((s) => s.id === serviceId) ?? provider.services[0];
  const { data, isPending, isError } = useNextFree(provider, service, 3);
  const slot = data?.find((s) => s.start_time === chosen?.start_time && s.date === chosen.date) ?? data?.[0];
  return (
    <Nota
      title={t('discovery.nextFree')}
      footer={
        <div className="grid gap-3">
          <Button asChild size="lg">
            <Link to={bookingAddress(provider, service, slot)} viewTransition>
              {slot ? t('discovery.bookAt', { time: slot.start_time }) : t('discovery.chooseTime')}
            </Link>
          </Button>
          {slot && (
            <Link to={bookingAddress(provider, service)} viewTransition className="link justify-self-center py-1">
              {t('discovery.otherTime')}
            </Link>
          )}
        </div>
      }
    >
      <NotaLines>
        <NotaLine
          label={<label htmlFor="quick-service">{t('booking.service')}</label>}
          value={
            <Select
              id="quick-service"
              className="-my-1 -ml-1 min-h-11 border-0 bg-transparent px-0 py-1 font-medium"
              value={service.id}
              onChange={(e) => {
                setServiceId(e.target.value);
                setChosen(undefined);
              }}
            >
              {provider.services.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.name}
                </option>
              ))}
            </Select>
          }
          note={service.name.length > 24 ? `${service.name}, ${duration(service.duration)}` : duration(service.duration)}
        />
        <NotaLine
          label={t('booking.time')}
          value={
            <div className="min-h-20">
              {slot && (
                <fieldset className="arrives" key={`${service.id} ${slot.date}`}>
                  <legend className="pb-2">{formatDate(slot.date, 'day')}</legend>
                  <ChoiceRow>
                    {data?.map((s) => (
                      <label key={s.start_time} className={`${choice} type-figure px-3 text-[1.0625rem]`}>
                        <input type="radio" name="quick" className="sr-only" checked={s.start_time === slot.start_time} onChange={() => setChosen(s)} />
                        {s.start_time}
                      </label>
                    ))}
                  </ChoiceRow>
                </fieldset>
              )}
              {!slot && !isPending && <p className="font-normal text-soft">{isError ? t('common.loadFailed') : t('discovery.noneSoon')}</p>}
            </div>
          }
        />
        <NotaLine total label={t('booking.total')} value={service.price ? rupiah(service.price) : t('common.free')} />
      </NotaLines>
    </Nota>
  );
}
