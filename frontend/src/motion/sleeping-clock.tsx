import type { AnimationItem } from 'lottie-web';
import { useEffect, useRef } from 'react';
import { cn } from '@/lib/cn';
import { still } from './living-ui';

/** A frame in which everything can be seen: the clock, its face, one sigh. */
const complete = 44;

/**
 * The clock of the front page, asleep. It breathes twice, which is under five
 * seconds, and then lies still. The player is loaded only here.
 */
export function SleepingClock({ className }: { className?: string }) {
  const box = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    let left = false;
    let player: AnimationItem | undefined;
    void Promise.all([import('lottie-web/build/player/lottie_light'), import('./sleeping-clock.json')]).then(
      ([{ default: lottie }, { default: drawing }]) => {
        if (left || !box.current) return;
        const quiet = still();
        // The player writes into the drawing, so it gets its own.
        const animation = lottie.loadAnimation({ container: box.current, renderer: 'svg', loop: 1, autoplay: !quiet, animationData: structuredClone(drawing) });
        if (quiet) animation.addEventListener('DOMLoaded', () => animation.goToAndStop(complete, true));
        player = animation;
      },
      // Without it the sentence on the card says the same.
      () => undefined
    );
    return () => {
      left = true;
      player?.destroy();
    };
  }, []);
  return <span ref={box} aria-hidden className={cn('sleeping-clock pointer-events-none block aspect-[200/226]', className)} />;
}
