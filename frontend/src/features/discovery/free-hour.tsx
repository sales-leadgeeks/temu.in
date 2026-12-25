import { type ReactNode, type RefObject, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useViewTransitionState } from 'react-router';
import type { Schemas } from '@/api/client';
import { Nota, NotaLine, NotaLines } from '@/components/nota';
import { Button } from '@/components/ui/button';
import { useDuration } from '@/lib/duration';
import { formatDate, rupiah } from '@/lib/format';
import { enter, glide, holdBack, press, push, still, typeIn } from '@/motion/living-ui';
import { SleepingNota } from '@/motion/sleeping-nota';
import '@/motion/living-ui.css';
import { bookingAddress, useNextFree } from './free-time';
import { Pen, penTip } from './pen';

const seen = 'temu.scene.hour';

/** The long version plays once per visit, and never for somebody who asked for no movement. */
function isDue() {
  try {
    return !still() && 'IntersectionObserver' in window && sessionStorage.getItem(seen) === null;
  } catch {
    return false;
  }
}

type Phase = 'waiting' | 'playing' | 'rest';

/**
 * The scene: what is known arrives, the pen writes the day and the hour, and the
 * nota comes one step closer to the hour. It starts when there is an hour and
 * its place can be seen; until then the printed form lies there.
 */
function useScene(card: RefObject<HTMLDivElement | null>, pen: RefObject<SVGSVGElement | null>, ready: boolean): Phase {
  const [phase, setPhase] = useState<Phase>(() => (isDue() ? 'waiting' : 'rest'));
  useEffect(() => {
    const [sheet, guide] = [card.current, pen.current];
    if (phase !== 'waiting' || !ready || !sheet || !guide) return;
    const [day, hour] = [...sheet.querySelectorAll('[data-ink]')];
    const play = async () => {
      sessionStorage.setItem(seen, '1');
      void holdBack([day, hour]);
      const parts = enter([...sheet.querySelectorAll('[data-part]')]);
      setPhase('playing');
      await parts;
      await glide(guide, day, { at: 'start', dy: 6, tip: penTip });
      await typeIn(day, { cps: 20, pen: guide, tip: penTip });
      await typeIn(hour, { cps: 15, pen: guide, tip: penTip });
      await glide(guide, null, { tip: penTip });
      setPhase('rest');
      await push(sheet);
    };
    const watch = new IntersectionObserver(
      ([entry]) => {
        if (!entry.isIntersecting) return;
        watch.disconnect();
        // Whatever goes wrong on the way, the nota ends up filled in.
        play().catch(() => setPhase('rest'));
      },
      // Not while it is behind the tabs at the bottom of a phone. Not 1: the card
      // is a little smaller while it waits, and the share stops at 0.9999998.
      { threshold: 0.9, rootMargin: '0px 0px -64px 0px' }
    );
    watch.observe(hour);
    return () => watch.disconnect();
  }, [card, pen, phase, ready]);
  return phase;
}

interface Props {
  /** Unknown while it is on its way. */
  provider?: Schemas['ProviderPage'];
  /** There is no business to show an hour of. */
  none?: boolean;
  failed?: boolean;
  /** Asking again after a failure. */
  busy?: boolean;
  retry: () => void;
}

/** The next free time of a real business, on the form that makes it yours. */
export function FreeHour({ provider, none, failed, busy, retry }: Props) {
  const { t } = useTranslation();
  const duration = useDuration();
  const card = useRef<HTMLDivElement>(null);
  const pen = useRef<SVGSVGElement>(null);
  const service = provider?.services[0];
  const free = useNextFree(provider, service, 1);
  const slot = free.data?.[0];
  const full = free.data?.length === 0;
  const wrong = failed || free.isLoadingError;
  const phase = useScene(card, pen, slot !== undefined);
  const address = provider && service ? bookingAddress(provider, service, slot) : '';
  // The nota that lies here is the one the booking page opens with.
  const travelling = useViewTransitionState(address);

  if (none || (provider && !service)) {
    return (
      <Nota card title={t('discovery.nextFree')}>
        <div className="grid min-h-72 content-center justify-items-center gap-3 p-5 text-soft">
          <SleepingNota />
          <p>{t('common.nothingYet')}</p>
        </div>
      </Nota>
    );
  }

  let when: ReactNode;
  if (wrong) {
    when = (
      <span role="alert" className="block min-h-21 font-normal text-ink">
        {t('common.loadFailed')}
      </span>
    );
  } else if (full) {
    when = (
      <span className="block font-normal text-ink">
        <SleepingNota className="-mt-1 mb-1 -ml-3" />
        {t('discovery.noneSoon')}
      </span>
    );
  } else {
    when = (
      <>
        <span data-ink className="block min-h-6">
          {slot && formatDate(slot.date, 'day')}
        </span>
        <span className="mt-1 flex h-14 items-center justify-between gap-3">
          <span data-ink className="type-figure text-[2.75rem] leading-none whitespace-nowrap">
            {slot && (
              <>
                {slot.start_time} <span className="text-lg">{provider?.timezone_label}</span>
              </>
            )}
          </span>
          <Pen ref={pen} className="relative z-1" />
        </span>
      </>
    );
  }

  const button = 'relative w-full rounded-xl';
  let footer: ReactNode;
  if (wrong) {
    footer = (
      <Button variant="secondary" size="lg" className={button} busy={busy || free.isFetching} onClick={() => void (free.isLoadingError ? free.refetch() : retry())}>
        {t('common.retry')}
      </Button>
    );
  } else if (free.data) {
    footer = (
      <Button asChild variant="secondary" size="lg" className={button} onClick={(event) => void press(event.currentTarget)}>
        <Link to={address} viewTransition>
          {full ? t('discovery.chooseTime') : t('home.bookThis')}
        </Link>
      </Button>
    );
  } else {
    footer = (
      <div role="status" className="running h-13 rounded-xl border-[1.5px] border-rule text-pen">
        <span className="sr-only">{t('common.loading')}</span>
      </div>
    );
  }

  return (
    <div ref={card} data-scene={phase === 'rest' || full || wrong ? undefined : phase}>
      <Nota
        card
        travels={travelling ? 'nota' : undefined}
        title={
          provider ? (
            <Link to={`/p/${provider.slug}`} viewTransition className="hover:text-pen hover:underline">
              {t('home.nextFreeAt', { name: provider.business_name })}
            </Link>
          ) : (
            // Most names take a second line on a phone.
            <span className="block max-sm:min-h-[2lh]">{t('discovery.nextFree')}</span>
          )
        }
        footer={footer}
      >
        <NotaLines>
          <NotaLine label={t('booking.time')} value={when} />
          <NotaLine label={t('booking.service')} value={<span data-part className="block min-h-6">{service?.name}</span>} note={<span data-part className="block min-h-6">{service && duration(service.duration)}</span>} />
          <NotaLine total label={t('booking.total')} value={<span data-part className="block min-h-9">{service && (service.price ? rupiah(service.price) : t('common.free'))}</span>} />
        </NotaLines>
      </Nota>
    </div>
  );
}
