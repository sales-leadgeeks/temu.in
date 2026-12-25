import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { countUp, enter, floatIn, open, press, sheen, still, turn } from './living-ui';

/** jsdom has no movements, so they are stand-ins that end when the test says so. */
function browser({ reduced }: { reduced: boolean }) {
  const ends: (() => void)[] = [];
  const animate = vi.fn(() => {
    const start = performance.now();
    return {
      finished: new Promise<void>((done) => ends.push(done)),
      get currentTime() {
        return performance.now() - start;
      }
    };
  });
  vi.stubGlobal('matchMedia', () => ({ matches: reduced }));
  Object.assign(Element.prototype, { animate });
  return { animate, end: () => ends.splice(0).forEach((done) => done()) };
}

const asTime = (m: number) => `${String(Math.floor(m / 60)).padStart(2, '0')}:${String(m % 60).padStart(2, '0')}`;

describe('living-ui', () => {
  let el: HTMLElement;
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['requestAnimationFrame', 'cancelAnimationFrame', 'performance'] });
    document.body.innerHTML = '<div><button>09:00</button></div>';
    el = document.querySelector('button')!;
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
    delete (Element.prototype as Partial<Element>).animate;
  });

  it('leaves everything as it is for somebody who asked for no movement', async () => {
    const { animate } = browser({ reduced: true });
    const before = document.body.innerHTML;
    expect(still()).toBe(true);
    await Promise.all([enter([el]), floatIn(el), turn(el, 0, 90), open(el), countUp(el, 540, { format: asTime }), sheen(el), press(el)]);
    expect(animate).not.toHaveBeenCalled();
    expect(document.body.innerHTML).toBe(before);
  });

  it('answers a second call during a movement with the first one, and cleans up', async () => {
    const { animate, end } = browser({ reduced: false });
    const [first, second] = [press(el), press(el)];
    expect(second).toBe(first);
    expect(document.querySelectorAll('.living-ring')).toHaveLength(1);
    end();
    await first;
    expect(document.querySelector('.living-ring')).toBeNull();
    void press(el);
    expect(animate).toHaveBeenCalledTimes(2);
  });

  it('counts through the hours and ends on the one that stood there', async () => {
    browser({ reduced: false });
    const counted = countUp(el, 540, { format: asTime });
    expect(el.textContent).toBe('00:00');
    vi.advanceTimersByTime(400);
    expect(el.textContent).toMatch(/^0[3-6]:\d\d$/);
    vi.advanceTimersByTime(500);
    await counted;
    expect(el.textContent).toBe('09:00');
  });

  it('does not write over a new hour that comes in while it counts', async () => {
    browser({ reduced: false });
    const counted = countUp(el, 540, { format: asTime });
    vi.advanceTimersByTime(200);
    (el.firstChild as Text).data = '10:30';
    vi.advanceTimersByTime(900);
    await counted;
    expect(el.textContent).toBe('10:30');
  });

  it('puts the hour back when the page is left halfway', async () => {
    browser({ reduced: false });
    const counted = countUp(el, 540, { format: asTime });
    vi.advanceTimersByTime(200);
    el.remove();
    vi.advanceTimersByTime(50);
    await counted;
    expect(el.textContent).toBe('09:00');
  });
});
