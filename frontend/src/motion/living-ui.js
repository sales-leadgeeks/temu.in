/**
 * Movements for a screen that explains itself once and then holds still.
 *
 * No dependencies: Web Animations, and CSS highlights for writing. Every function
 * returns a promise that is kept when the movement is over, goes straight to the
 * last frame under prefers-reduced-motion, and answers a second call during a
 * movement with the first one, because React's StrictMode runs effects twice.
 */

const arriving = 'cubic-bezier(.22,1,.36,1)';
const travelling = 'cubic-bezier(.65,0,.35,1)';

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
  const kinds = running.get(el) ?? new Map();
  running.set(el, kinds);
  if (!kinds.has(kind)) {
    const end = () => void kinds.delete(kind);
    // A movement that is cut short, by leaving the page for example, is over too.
    kinds.set(kind, move().then(end, end));
  }
  return kinds.get(kind);
}

/** @param {number} ms */
const pause = (ms) => new Promise((done) => setTimeout(done, ms));

/**
 * Parts arrive one after the other: a fade, a rise of 28 px, and the last bit of size.
 * @param {Element[]} els
 */
export async function enter(els, { gap = 60 } = {}) {
  if (still()) return;
  await Promise.all(
    els.map((el, i) =>
      once(el, 'enter', () => el.animate([{ opacity: 0, transform: 'translateY(28px) scale(.94)' }, {}], { duration: 420, delay: i * gap, easing: arriving, fill: 'backwards' }).finished)
    )
  );
}

// Writing hides letters with a CSS highlight. The text itself is never touched:
// it keeps its place, screen readers have the whole line from the start, and
// React finds its nodes as it left them.
const unwritten = 'living-unwritten';

/** The letters of an element, each as [text node, offset]. @param {Element} el @returns {[Text, number][]} */
function letters(el) {
  const walker = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
  /** @type {[Text, number][]} */
  const all = [];
  while (walker.nextNode()) {
    const node = /** @type {Text} */ (walker.currentNode);
    for (let i = 0; i < node.length; i++) all.push([node, i]);
  }
  return all;
}

/** @type {WeakMap<Element, Range>} */
const hidden = new WeakMap();

/** Hides an element's text from a letter on, or shows all of it. @param {Element} el @param {[Text, number]} [from] */
function hideFrom(el, from) {
  if (!('highlights' in CSS)) return;
  const highlight = CSS.highlights.get(unwritten) ?? new Highlight();
  CSS.highlights.set(unwritten, highlight);
  const before = hidden.get(el);
  if (before) highlight.delete(before);
  hidden.delete(el);
  if (!from) return;
  const range = document.createRange();
  range.selectNodeContents(el);
  range.setStart(...from);
  highlight.add(range);
  hidden.set(el, range);
}

/** Keeps lines back until typeIn writes them. @param {Element[]} els */
export async function holdBack(els) {
  if (still()) return;
  for (const el of els) {
    const [first] = letters(el);
    if (first) hideFrom(el, first);
  }
}

/**
 * Writes the text of an element once, letter by letter. A guide given as `pen`
 * follows with its tip where the next letter comes.
 * @param {Element} el
 * @param {{ cps?: number, pen?: Element, tip?: [number, number] }} [options]
 */
export function typeIn(el, { cps = 15, pen, tip = [0, 1] } = {}) {
  if (still()) return Promise.resolve(hideFrom(el));
  return once(el, 'type', async () => {
    const all = letters(el);
    const start = performance.now();
    try {
      for (let i = 0; i < all.length && el.isConnected; i++) {
        hideFrom(el, all[i]);
        if (pen) {
          const letter = document.createRange();
          letter.setStart(...all[i]);
          letter.setEnd(all[i][0], all[i][1] + 1);
          const box = letter.getBoundingClientRect();
          // Up and down a little, as a hand does.
          moveTip(pen, box.left, box.bottom - box.height * (i % 2 ? 0.3 : 0.18), tip);
        }
        // Counted from the start, so that a slow frame does not make it longer.
        await pause(Math.max(0, start + ((i + 1) * 1000) / cps - performance.now()));
      }
    } finally {
      hideFrom(el);
    }
  });
}

/** Where a guide is, and what it takes to bring its tip to a point on the screen. @param {Element} guide @param {number} x @param {number} y @param {[number, number]} tip */
function wayTo(guide, x, y, tip) {
  const style = getComputedStyle(guide);
  const now = new DOMMatrixReadOnly(style.transform);
  const box = guide.getBoundingClientRect();
  // A parent that is scaled at the moment changes what a pixel is worth. An SVG
  // has no offsetWidth, so its own size comes from the computed style.
  const scale = box.width / parseFloat(style.width) || 1;
  return { from: [now.e, now.f], to: [now.e + (x - box.left - box.width * tip[0]) / scale, now.f + (y - box.top - box.height * tip[1]) / scale] };
}

/** @param {Element} guide @param {number} x @param {number} y @param {[number, number]} tip */
function moveTip(guide, x, y, tip) {
  const { to } = wayTo(guide, x, y, tip);
  /** @type {HTMLElement | SVGElement} */ (guide).style.transform = `translate(${to[0]}px, ${to[1]}px)`;
}

/**
 * The guide flies a gentle curve and stops beside the target, at its end or its
 * start. Without a target it goes back to its own place in the page.
 * @param {HTMLElement | SVGElement} guide
 * @param {Element | null} target
 * @param {{ dx?: number, dy?: number, at?: 'start' | 'end', tip?: [number, number] }} [options]
 */
export function glide(guide, target, { dx = 0, dy = 0, at = 'end', tip = [0, 1] } = {}) {
  const box = target?.getBoundingClientRect();
  const to = box ? wayTo(guide, (at === 'end' ? box.right : box.left) + dx, box.top + box.height / 2 + dy, tip).to : [0, 0];
  const land = () => {
    guide.style.transform = target ? `translate(${to[0]}px, ${to[1]}px)` : '';
  };
  if (still()) return Promise.resolve(land());
  return once(guide, 'glide', async () => {
    const [[x0, y0], [x1, y1]] = [wayTo(guide, 0, 0, tip).from, to];
    const lift = Math.min(56, Math.hypot(x1 - x0, y1 - y0) / 4);
    const path = Array.from({ length: 13 }, (_, i) => {
      const p = i / 12;
      return { transform: `translate(${x0 + (x1 - x0) * p}px, ${y0 + (y1 - y0) * p - lift * 4 * p * (1 - p)}px)` };
    });
    const flight = guide.animate(path, { duration: 600, easing: travelling });
    land();
    await flight.finished;
  });
}

/**
 * One slow step closer, to the size it has on the page.
 * @param {Element} el
 * @param {{ from?: number, ms?: number }} [options]
 */
export function push(el, { from = 0.965, ms = 700 } = {}) {
  if (still()) return Promise.resolve();
  return once(el, 'push', () => el.animate([{ scale: from }, { scale: 1 }], { duration: ms, easing: travelling }).finished);
}

/**
 * A button gives way and sends out one ring. It never waits for the end.
 * @param {Element} button
 */
export function press(button) {
  if (still()) return Promise.resolve();
  return once(button, 'press', async () => {
    const ring = document.createElement('span');
    ring.className = 'living-ring';
    ring.setAttribute('aria-hidden', 'true');
    button.append(ring);
    try {
      await Promise.all([
        button.animate([{ scale: 1 }, { scale: 0.95 }, { scale: 1 }], { duration: 260, easing: arriving }).finished,
        ring.animate([{ opacity: 0.7, transform: 'scale(1)' }, { opacity: 0, transform: 'scale(1.12, 1.5)' }], { duration: 480, easing: arriving }).finished
      ]);
    } finally {
      ring.remove();
    }
  });
}
