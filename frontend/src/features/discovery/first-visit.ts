import { still } from '@/motion/living-ui';

const key = 'temu.scene.hour';

/** The long version plays once per visit, and never for somebody who asked for no movement. */
export function isFirstVisit() {
  try {
    return !still() && 'IntersectionObserver' in window && sessionStorage.getItem(key) === null;
  } catch {
    return false;
  }
}

export function firstVisitIsOver() {
  sessionStorage.setItem(key, '1');
}
