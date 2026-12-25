// Draws src/motion/sleeping-clock.json: the clock of the front page, asleep, for
// when there is no free hour. The same shapes as clock.tsx in the same place.
// Shape layers and gradient fills only, no expressions.
// Run: node scripts/make-sleeping-clock.mjs
import { writeFileSync } from 'node:fs';

const length = 72; // 2.4 s at 30 frames; the component plays it twice
const rgb = (hex) => [0, 2, 4].map((i) => +(parseInt(hex.slice(i, i + 2), 16) / 255).toFixed(3));

const fixed = (k) => ({ a: 0, k });
const ease = { i: { x: [0.4], y: [1] }, o: { x: [0.6], y: [0] } };
/** [[frame, value], …] with a soft start and end between them. */
const moving = (...keys) => ({ a: 1, k: keys.map(([t, s], i) => ({ t, s: [s].flat(), ...(i < keys.length - 1 && ease) })) });
const place = ({ p = [0, 0], a = [0, 0], s = fixed([100, 100]), r = fixed(0), o = fixed(100) } = {}) => ({ p: Array.isArray(p) ? fixed(p) : p, a: fixed(a), s, r, o });

const path = (v, i, o, c = false) => ({ ty: 'sh', ks: fixed({ v, i: i ?? v.map(() => [0, 0]), o: o ?? v.map(() => [0, 0]), c }) });
const round = (x, y, r, ry = r) => ({ ty: 'el', p: fixed([x, y]), s: fixed([r * 2, ry * 2]) });
const box = (x, y, w, h, r) => ({ ty: 'rc', p: fixed([x + w / 2, y + h / 2]), s: fixed([w, h]), r: fixed(r) });
const stroke = (hex, w, o = 100) => ({ ty: 'st', c: fixed(rgb(hex)), o: fixed(o), w: fixed(w), lc: 2, lj: 2 });
/** stops: [offset, hex, opacity]. From s to e; radial when `radial`. */
const gradient = (s, e, stops, radial = false) => ({
  ty: 'gf', t: radial ? 2 : 1, o: fixed(100), r: 1, s: fixed(s), e: fixed(e), ...(radial && { h: fixed(0), a: fixed(0) }),
  g: { p: stops.length, k: fixed([...stops.flatMap(([at, hex]) => [at, ...rgb(hex)]), ...(stops.some(([, , o]) => o !== undefined) ? stops.flatMap(([at, , o = 1]) => [at, o]) : [])]) }
});
const group = (it, at) => ({ ty: 'gr', it: [...it, { ty: 'tr', ...place(at) }] });
const layer = (nm, shapes, ks) => ({ ty: 4, nm, ip: 0, op: length, st: 0, ks: place(ks), shapes });

const [x, y] = [100, 122];
const leg = (from, to) => gradient([0, from], [0, to], [[0, '1c7f80'], [1, '0b4a57']]);
// A part on the right, and the same part mirrored for the left.
const pair = (it, at) => [1, -1].map((side) => group([group(it, at)], { p: [x, 0], s: fixed([side * 100, 100]) }));
const bell = [
  group([path([[24, 42], [45, 26], [30, 43], [26, 46]], [[0, 0], [-10, 0], [2, -11], [-3, 0]], [[2, -8], [-13, 5], [-1, 4], [-3, 0]], true), gradient([24, 26], [40, 46], [[0, 'ffffff'], [1, 'f4ffc4']])]),
  group([path([[17, 50], [46, 21], [75, 50], [69, 55], [23, 55]], [[0, 3], [-16, 0], [0, -16], [4, 0], [0, 0]], [[0, -16], [16, 0], [0, 3], [0, 0], [-4, 0]], true), gradient([29, 21], [63, 55], [[0, 'f4ffc4'], [0.45, 'c6ee62'], [1, '2fa883']])]),
  group([box(42.5, 44, 7, 20, 3), leg(44, 64)])
];
// An eyelid: one soft arc, hanging down.
const lid = (cx) => path([[cx - 10, 116], [cx, 122.5], [cx + 10, 116]], [[0, 0], [-6, 0], [-2, 4]], [[2, 4], [6, 0], [0, 0]]);
const zed = (size) => path([[0, 0], [size, 0], [0, size], [size, size]]);

// It lies a little to one side and breathes from its feet.
const clock = layer(
  'clock',
  [
    group([lid(x - 24), lid(x + 20), stroke('0f3b3e', 4.4)]),
    group([path([[x - 7, 138], [x - 1, 141], [x + 5, 138]], [[0, 0], [-3, 0], [-1, 2]], [[1, 2], [3, 0], [0, 0]]), stroke('0f3b3e', 3.4)]),
    group([round(x - 35, 133, 8, 5), round(x + 31, 133, 8, 5), gradient([x, 128], [x, 138], [[0, 'b9ee7c'], [1, '4fd6a0']])], { o: fixed(55) }),
    group([round(x, y, 60.5), gradient([x - 10, y - 24], [x + 60, y + 60], [[0, 'ffffff'], [0.6, 'f3fcf8'], [1, 'bfe6e2']], true)]),
    group([round(x, y, 65), gradient([x - 14, y - 65], [x + 14, y + 65], [[0, '2f7f7d'], [0.55, '49a98f'], [1, 'f2fffb']])]),
    group([path([[31, 106], [85, 52]], [[0, 0], [-27, 7]], [[7, -27], [0, 0]]), stroke('ffffff', 7, 88)]),
    group([path([[163, 156], [130, 187]], [[0, 0], [13, -6]], [[-7, 14], [0, 0]]), stroke('c9f6ff', 4, 60)]),
    group([round(x, y, 82), gradient([88, 99], [196, 99], [[0, '0a4650', 0], [0.68, '0a4650', 0], [1, '0a4650', 0.62]], true)]),
    group([round(x, y, 82), gradient([35, 40], [158, 204], [[0, 'ecff9a'], [0.3, 'b9ee7c'], [0.62, '4fd6a0'], [1, '3fb0e4']])]),
    group([round(x, 20, 9.5), gradient([96, 15], [108, 27], [[0, 'fbffe4'], [0.45, 'd8f26a'], [1, '3aa877']], true)]),
    group([box(95, 20, 10, 26, 5), leg(20, 46)]),
    ...pair(bell, { p: [46, 48], a: [46, 48], r: fixed(38) }),
    ...pair([box(44, 180, 17, 33, 8.5), leg(180, 213)], { p: [52, 196], a: [52, 196], r: fixed(-32) })
  ],
  { p: [x, 208], a: [x, 208], r: fixed(-5), s: moving([0, [100, 100]], [30, [101.4, 102.6]], [length, [100, 100]]) }
);
const shadow = layer('shadow', [group([round(0, 0, 84), gradient([0, 0], [84, 0], [[0, '0a4650', 0.5], [0.5, '149272', 0.26], [1, '4fd6a0', 0]], true)], { p: [104, 209], s: fixed([100, 18]) })]);
// Two sighs that rise over the dial and thin out, one after the other.
const sigh = (nm, size, from, p0, p1) =>
  layer(nm, [group([zed(size), stroke('0b6a6c', 3)])], { p: moving([from, p0], [from + 40, p1]), r: fixed(8), o: moving([from, 0], [from + 12, 100], [from + 26, 100], [from + 40, 0]) });

const animation = { v: '5.7.4', nm: 'sleeping clock', fr: 30, ip: 0, op: length, w: 200, h: 226, ddd: 0, assets: [], layers: [sigh('sigh 1', 7, 0, [118, 98], [123, 84]), sigh('sigh 2', 10, 26, [120, 95], [128, 75]), clock, shadow] };

const out = JSON.stringify(animation);
writeFileSync(new URL('../src/motion/sleeping-clock.json', import.meta.url), out + '\n');
console.log(`sleeping-clock.json ${(out.length / 1024).toFixed(1)} KB`);
