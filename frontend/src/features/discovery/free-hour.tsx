import { type PointerEvent, type ReactNode, type RefObject, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useViewTransitionState } from 'react-router';
import type { Schemas } from '@/api/client';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/cn';
import { useDuration } from '@/lib/duration';
import { formatDate, rupiah } from '@/lib/format';
import { countUp, floatIn, open, press, sheen, turn } from '@/motion/living-ui';
import { SleepingClock } from '@/motion/sleeping-clock';
import '@/motion/living-ui.css';
import { Clock } from './clock';
import { firstVisitIsOver } from './first-visit';
import { bookingAddress, useNextFree } from './free-time';

const minutesOf = (time: string) => Number(time.slice(0, 2)) * 60 + Number(time.slice(3));
const timeOf = (minutes: number) => `${String(Math.floor(minutes / 60)).padStart(2, '0')}:${String(minutes % 60).padStart(2, '0')}`;

/**
 * Time runs to the free hour: the hands and the number get there together, the
 * slice for the appointment opens, and one band of light crosses the card.
 */
async function runTo(time: string, stage: HTMLElement) {
  const [card, number, hour, minute, slice] = ['.ls-color', '[data-count]', '[data-hand=hour]', '[data-hand=minute]', '[data-slice]'].map((part) => stage.querySelector(part));
  if (!card || !number || !hour || !minute || !slice) return;
  const [m, h] = [minutesOf(time) % 60, minutesOf(time) / 60];
  await Promise.all([
    countUp(number, minutesOf(time), { format: timeOf }),
    turn(hour, 0, (h % 12) * 30),
    // Not once for every hour: that would only be a blur.
    turn(minute, m * 6 - 720, m * 6),
    open(slice, { delay: 680 })
  ]);
  await sheen(card);
}

/** The clock comes down as soon as there is an hour. Time runs when the number can be seen, which on a phone may be later. */
function useScene(stage: RefObject<HTMLElement | null>, first: boolean, time: string | undefined) {
  const [phase, setPhase] = useState<'waiting' | 'playing' | 'rest'>(first ? 'waiting' : 'rest');
  useLayoutEffect(() => {
    const clock = stage.current?.querySelector('[data-clock]');
    if (phase === 'waiting' && time && clock) void floatIn(clock);
  }, [stage, phase, time]);
  useEffect(() => {
    const number = stage.current?.querySelector('[data-count]');
    if (phase !== 'waiting' || !time || !number) return;
    const watch = new IntersectionObserver(
      ([entry]) => {
        if (!entry.isIntersecting) return;
        watch.disconnect();
        firstVisitIsOver();
        const over = () => setPhase('rest');
        // Whatever goes wrong on the way, the hour ends up standing there.
        if (stage.current) runTo(time, stage.current).then(over, over);
        setPhase('playing');
      },
      // Not while it is behind the tabs at the bottom of a phone.
      { threshold: 0.6, rootMargin: '0px 0px -76px 0px' }
    );
    watch.observe(number);
    return () => watch.disconnect();
  }, [stage, phase, time]);
  return phase;
}

/** The light in the card follows the pointer. */
function light(event: PointerEvent<HTMLElement>) {
  const box = event.currentTarget.getBoundingClientRect();
  event.currentTarget.style.setProperty('--mx', `${event.clientX - box.left}px`);
  event.currentTarget.style.setProperty('--my', `${event.clientY - box.top}px`);
}

interface Props {
  /** The first time on this page in this visit: the hour arrives with a scene. */
  first: boolean;
  /** Unknown while it is on its way. */
  provider?: Schemas['ProviderPage'];
  /** There is no business to show an hour of. */
  none?: boolean;
  failed?: boolean;
  /** Asking again after a failure. */
  busy?: boolean;
  retry: () => void;
}

/** The next free time of a real business: the one card of colour, with a clock that stands at that time. */
export function FreeHour({ first, provider, none, failed, busy, retry }: Props) {
  const { t } = useTranslation();
  const duration = useDuration();
  const stage = useRef<HTMLElement>(null);
  const service = provider?.services[0];
  const free = useNextFree(provider, service, 1);
  const slot = free.data?.[0];
  const full = free.data?.length === 0;
  const wrong = failed || free.isLoadingError;
  const nobody = none || (provider !== undefined && !service);
  const address = provider && service ? bookingAddress(provider, service, slot) : '';
  const phase = useScene(stage, first, slot?.start_time);
  // The glass that lies here is the nota the booking page opens with.
  const travelling = useViewTransitionState(address);

  const said = wrong ? t('common.loadFailed') : nobody ? t('common.nothingYet') : full ? t('discovery.noneSoon') : undefined;

  let action: ReactNode;
  if (wrong) {
    action = (
      <Button variant="pill" size="lg" className="w-full" busy={busy || free.isFetching} onClick={() => void (free.isLoadingError ? free.refetch() : retry())}>
        {t('common.retry')}
      </Button>
    );
  } else if (free.data) {
    action = (
      <Button asChild variant="pill" size="lg" className="w-full" onClick={(event) => void press(event.currentTarget)}>
        <Link to={address} viewTransition>
          {full ? t('discovery.chooseTime') : t('home.bookThis')}
        </Link>
      </Button>
    );
  } else {
    action = (
      <div role="status" className="ls-well running h-13 rounded-full text-pen">
        <span className="sr-only">{t('common.loading')}</span>
      </div>
    );
  }

  return (
    <section ref={stage} data-lands data-scene={phase === 'rest' || said ? undefined : phase} className="relative">
      <div className="ls-color p-2" onPointerMove={light}>
        <div className="px-4 pt-4 pb-5 sm:px-6 sm:pt-6">
          <h2 className="min-h-[2lh] pr-28 text-lg leading-snug font-bold sm:pr-36 sm:text-xl">
            {provider ? (
              <Link to={`/p/${provider.slug}`} viewTransition className="hover:underline">
                {t('home.nextFreeAt', { name: provider.business_name })}
              </Link>
            ) : (
              t('discovery.nextFree')
            )}
          </h2>
          {/* As high with a sentence in it as with an hour. */}
          <div className="mt-2.5 min-h-32 sm:mt-6 sm:min-h-34">
            {said ? (
              <p role={wrong ? 'alert' : undefined} className="max-w-[17rem] text-lg text-soft max-sm:pt-7">
                {said}
              </p>
            ) : (
              slot && (
                <dl>
                  <dt className="sr-only">{t('booking.time')}</dt>
                  <dd className="text-lg font-medium text-soft">{formatDate(slot.date, 'day')}</dd>
                  <dd className="type-figure mt-1 text-[clamp(4.5rem,23vw,5.75rem)] leading-[0.95] whitespace-nowrap sm:text-[7rem]">
                    <span data-count>{slot.start_time}</span> <span className="text-2xl">{provider?.timezone_label}</span>
                  </dd>
                </dl>
              )
            )}
          </div>
        </div>
        {!nobody && (
          <div className="ls-glass relative grid gap-4 p-4 sm:p-5" style={travelling ? { viewTransitionName: 'nota' } : undefined}>
            <dl className="grid min-h-18 grid-cols-[1fr_auto] gap-x-6">
              {service && (
                <>
                  <div>
                    <dt className="type-small text-soft">{t('booking.service')}</dt>
                    <dd className="text-lg leading-snug font-bold">{service.name}</dd>
                    <dd className="text-soft">{duration(service.duration)}</dd>
                  </div>
                  <div className="text-right">
                    <dt className="type-small text-soft">{t('booking.total')}</dt>
                    <dd className="type-figure text-[1.75rem] leading-tight">{service.price ? rupiah(service.price) : t('common.free')}</dd>
                  </div>
                </>
              )}
            </dl>
            {action}
          </div>
        )}
      </div>
      {/* Beside the card and not in it, because the card cuts off what leaves it. */}
      <div data-clock className={cn('pointer-events-none absolute -top-13 -right-2 w-34 sm:-top-18 sm:-right-7 sm:w-49', phase === 'waiting' && !slot && !said && 'opacity-0')}>
        {nobody || full ? <SleepingClock /> : <Clock time={slot?.start_time} minutes={slot && service?.duration} />}
      </div>
    </section>
  );
}
