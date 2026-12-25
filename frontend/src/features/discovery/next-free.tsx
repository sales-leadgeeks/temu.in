import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import type { Schemas } from '@/api/client';
import { Nota, NotaLine, NotaLines } from '@/components/nota';
import { Button } from '@/components/ui/button';
import { choice, ChoiceRow, Select } from '@/components/ui/form';
import { useDuration } from '@/lib/duration';
import { formatDate, rupiah } from '@/lib/format';
import { bookingAddress, useNextFree } from './free-time';

/** Beside the price list: choose a service, take one of the next times, or go and look for another. */
export function QuickBooking({ provider }: { provider: Schemas['ProviderPage'] }) {
  const { t } = useTranslation();
  const duration = useDuration();
  const [serviceId, setServiceId] = useState(provider.services[0].id);
  const [chosen, setChosen] = useState<Schemas['TimeSlot']>();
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
