/**
 * Movements for a screen that explains itself once and then holds still.
 *
 * No dependencies, only Web Animations. Every function returns a promise that is
 * kept when the movement is over, goes straight to the last frame under
 * prefers-reduced-motion, and answers a second call during a movement with the
 * first one, because React's StrictMode runs effects twice.
 */

const arriving = 'cubic-bezier(.22,1,.36,1)';
const travelling = 'cubic-bezier(.65,0,.35,1)';
/** The same curve for what is counted. @param {number} p */
const travel = (p) => (p < 0.5 ? 4 * p ** 3 : 1 - (2 - 2 * p) ** 3 / 2);

/** Whether anything may move here at all. */
export function still() {
  return !Element.prototype.animate || !window.matchMedia || window.matchMedia('(prefers-reduced-motion: reduce)').matches;
}

/** @type {WeakMap<Element, Map<string, Promise<void>>>} */
const running = new WeakMap();

/**
 * One movement of a kind per element at a time.
 * @param {Element} el
 * @param {string} kind
 * @param {() => Promise<unknown>} move
 * @returns {Promise<void>}
 */
function once(el, kind, move) {
  if (still()) return Promise.resolve();
  const kinds = running.get(el) ?? new Map();
  running.set(el, kinds);
  if (!kinds.has(kind)) {
    const end = () => void kinds.delete(kind);
    // A movement that is cut short, by leaving the page for example, is over too.
    kinds.set(kind, move().then(end, end));
  }
  return kinds.get(kind);
}

/**
 * Cards land one after the other: a fade, a rise of 28 px, and the last bit of size.
 * @param {Element[]} els
 */
export async function enter(els, { gap = 60 } = {}) {
  await Promise.all(
    els.map((el, i) =>
      once(el, 'enter', () => el.animate([{ opacity: 0, transform: 'translateY(28px) scale(.94)' }, {}], { duration: 420, delay: i * gap, easing: arriving, fill: 'backwards' }).finished)
    )
  );
}

/** An object comes down from above, goes a little too far, and settles. @param {Element} el */
export function floatIn(el) {
  return once(
    el,
    'float',
    () =>
      el.animate(
        [
          { opacity: 0, transform: 'translateY(-44px) rotate(-13deg) scale(.86)', easing: arriving },
          { opacity: 1, transform: 'translateY(7px) rotate(4deg) scale(1.02)', offset: 0.55, easing: 'ease-in-out' },
          { transform: 'translateY(-2px) rotate(-1.5deg)', offset: 0.8, easing: 'ease-in-out' },
          { transform: 'none' }
        ],
        { duration: 800 }
      ).finished
  );
}

/**
 * Turns something to where it stands, starting from another angle. Slow, fast, slow, like countUp.
 * @param {Element} el
 * @param {number} from in degrees
 * @param {number} to
 */
export function turn(el, from, to, { ms = 800 } = {}) {
  return once(el, 'turn', () => el.animate([{ transform: `rotate(${from}deg)` }, { transform: `rotate(${to}deg)` }], { duration: ms, easing: travelling }).finished);
}

/** Something small opens from its own middle, after `delay`. @param {Element} el */
export function open(el, { delay = 0 } = {}) {
  return once(el, 'open', () => el.animate([{ opacity: 0, transform: 'scale(.4)' }, {}], { duration: 360, delay, easing: arriving, fill: 'backwards' }).finished);
}

/**
 * Counts from nothing to what stands there. The text of the element is the end
 * already; if somebody else writes it on the way, that stays.
 * @param {Element} el with one text in it
 * @param {number} to
 * @param {{ ms?: number, format?: (value: number) => string }} [options]
 */
export function countUp(el, to, { ms = 800, format = String } = {}) {
  return once(
    el,
    'count',
    () =>
      new Promise((done) => {
        const text = /** @type {Text} */ (el.firstChild);
        const end = text.data;
        // An empty movement keeps the time, so that this starts in the same frame as
        // what moves beside it, however long that frame takes.
        const timer = el.animate(null, { duration: ms });
        let mine = end;
        const step = () => {
          if (text.data !== mine) return done(undefined);
          const p = timer.playState === 'finished' ? 1 : Number(timer.currentTime ?? 0) / ms;
          text.data = mine = p < 1 && el.isConnected ? format(Math.round(to * travel(p))) : end;
          if (mine === end && p >= 1) done(undefined);
          else if (el.isConnected) requestAnimationFrame(step);
          else done(undefined);
        };
        step();
      })
  );
}

/** Something that is there for one movement and gone after it. @param {string} name */
function prop(name) {
  const span = document.createElement('span');
  span.className = name;
  span.setAttribute('aria-hidden', 'true');
  return span;
}

/** One soft band of light crosses a card, behind what is written on it. @param {Element} card */
export function sheen(card) {
  return once(card, 'sheen', async () => {
    const band = prop('living-sheen');
    card.append(band);
    try {
      await band.animate([{ transform: 'translateX(-130%) skewX(-18deg)' }, { transform: 'translateX(330%) skewX(-18deg)' }], { duration: 1300, easing: travelling }).finished;
    } finally {
      band.remove();
    }
  });
}

/**
 * One ring goes out from a button that was pressed. That it sinks is in the
 * stylesheet. The ring is beside the button, because a glossy one cuts off
 * whatever leaves it.
 * @param {HTMLElement} button
 */
export function press(button) {
  return once(button, 'press', async () => {
    const ring = prop('living-ring');
    Object.assign(ring.style, {
      left: `${button.offsetLeft}px`,
      top: `${button.offsetTop}px`,
      width: `${button.offsetWidth}px`,
      height: `${button.offsetHeight}px`
    });
    button.after(ring);
    try {
      await ring.animate([{ opacity: 0.9, transform: 'scale(1)' }, { opacity: 0, transform: 'scale(1.16, 1.42)' }], { duration: 520, easing: arriving }).finished;
    } finally {
      ring.remove();
    }
  });
}
