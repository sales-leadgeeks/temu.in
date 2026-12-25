import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { enter, glide, press, push, still, typeIn } from './living-ui';

/** jsdom has neither movements nor highlights, so they are stand-ins that end when the test says so. */
function browser({ reduced }: { reduced: boolean }) {
  const ends: (() => void)[] = [];
  const animate = vi.fn(() => ({ finished: new Promise<void>((done) => ends.push(done)) }));
  vi.stubGlobal('matchMedia', () => ({ matches: reduced }));
  vi.stubGlobal('CSS', { highlights: new Map<string, Set<Range>>() });
  vi.stubGlobal('Highlight', Set);
  Object.assign(Element.prototype, { animate });
  Range.prototype.getBoundingClientRect = () => new DOMRect();
  return { animate, end: () => ends.splice(0).forEach((done) => done()) };
}

const hidden = () => (CSS.highlights as unknown as Map<string, Set<Range>>).get('living-unwritten')?.size ?? 0;

describe('living-ui', () => {
  let el: HTMLElement;
  beforeEach(() => {
    vi.stubGlobal('DOMRect', class { left = 0; bottom = 0; height = 0; });
    document.body.innerHTML = '<button>09:00 <b>WITA</b></button>';
    el = document.querySelector('button')!;
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
    delete (Element.prototype as Partial<Element>).animate;
  });

  it('goes straight to the last frame for somebody who asked for no movement', async () => {
    const { animate } = browser({ reduced: true });
    expect(still()).toBe(true);
    await Promise.all([enter([el]), typeIn(el), press(el), push(el), glide(el, null)]);
    expect(animate).not.toHaveBeenCalled();
    expect(hidden()).toBe(0);
    expect(el.innerHTML).toBe('09:00 <b>WITA</b>');
  });

  it('answers a second call during a movement with the first one', async () => {
    const { animate, end } = browser({ reduced: false });
    const [first, second] = [press(el), press(el)];
    expect(second).toBe(first);
    expect(el.querySelectorAll('.living-ring')).toHaveLength(1);
    expect(animate).toHaveBeenCalledTimes(2); // the button and its ring
    end();
    await first;
    expect(el.querySelector('.living-ring')).toBeNull();
    void press(el);
    expect(animate).toHaveBeenCalledTimes(4);
  });

  it('writes without touching the text, and hides nothing at the end', async () => {
    vi.useFakeTimers();
    browser({ reduced: false });
    const written = typeIn(el, { cps: 10 });
    await vi.advanceTimersByTimeAsync(350);
    expect(hidden()).toBe(1);
    expect(el.innerHTML).toBe('09:00 <b>WITA</b>');
    await vi.advanceTimersByTimeAsync(1000);
    await written;
    expect(hidden()).toBe(0);
  });

  it('hides nothing when the page is left halfway', async () => {
    vi.useFakeTimers();
    browser({ reduced: false });
    const written = typeIn(el, { cps: 10 });
    await vi.advanceTimersByTimeAsync(250);
    el.remove();
    await vi.advanceTimersByTimeAsync(200);
    await written;
    expect(hidden()).toBe(0);
  });
});
