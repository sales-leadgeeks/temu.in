// Draws src/motion/sleeping-nota.json: a nota that is asleep, for a business
// with no free time in the next two weeks. Shape layers only, no expressions.
// Run: node scripts/make-sleeping-nota.mjs
import { writeFileSync } from 'node:fs';

const [green, pale, blue, white] = ['0a5c47', 'b9d2c8', '2338c4', 'ffffff'].map((hex) => [0, 2, 4].map((i) => +(parseInt(hex.slice(i, i + 2), 16) / 255).toFixed(3)));
const length = 72; // 2.4 s at 30 frames; the component plays it twice

const fixed = (k) => ({ a: 0, k });
const ease = { i: { x: [0.4], y: [1] }, o: { x: [0.6], y: [0] } };
/** [[frame, value], …] with a soft start and end between them. */
const moving = (...keys) => ({ a: 1, k: keys.map(([t, s], i) => ({ t, s: [s].flat(), ...(i < keys.length - 1 && ease) })) });
const place = ({ p = [0, 0], a = [0, 0], s = fixed([100, 100]), r = fixed(0), o = fixed(100) } = {}) => ({ p: Array.isArray(p) ? fixed(p) : p, a: fixed(a), s, r, o });

const path = (v, closed = false, i = v.map(() => [0, 0]), o = v.map(() => [0, 0])) => ({ ty: 'sh', ks: fixed({ v, i, o, c: closed }) });
const box = (x, y, w, h, r) => ({ ty: 'rc', p: fixed([x + w / 2, y + h / 2]), s: fixed([w, h]), r: fixed(r) });
const stroke = (c, w) => ({ ty: 'st', c: fixed(c), o: fixed(100), w: fixed(w), lc: 2, lj: 2 });
const fill = (c) => ({ ty: 'fl', c: fixed(c), o: fixed(100) });
const group = (...it) => ({ ty: 'gr', it: [...it, { ty: 'tr', ...place() }] });
// `cl` becomes a class, so that the styles can give the sighs the blue of the dark theme.
const layer = (nm, shapes, ks, cl) => ({ ty: 4, nm, ...(cl && { cl }), ip: 0, op: length, st: 0, ks: place(ks), shapes });

// An eyelid: one soft arc, hanging down.
const lid = (x, y) => path([[x - 7, y], [x, y + 4.5], [x + 7, y]], false, [[0, 0], [-4, 0], [-1.5, 3]], [[1.5, 3], [4, 0], [0, 0]]);
const zed = (size) => path([[0, 0], [size, 0], [0, size], [size, size]]);

// It lies a little to one side and breathes from its foot.
const breath = moving([0, [100, 100]], [30, [102, 104]], [length, [100, 100]]);
const sheet = layer(
  'nota',
  [
    group(lid(-13, -4), lid(13, -4), stroke(blue, 3)),
    group(path([[-4, 10], [4, 10]]), stroke(blue, 2.6)),
    group(path([[-31, -24], [31, -24]]), path([[-31, -20], [31, -20]]), stroke(green, 1.6)),
    group(path([[-31, 22], [31, 22]]), path([[-31, 32], [31, 32]]), stroke(pale, 1.6)),
    group(box(-32, -40, 64, 82, 9), fill(white), stroke(green, 2.4))
  ],
  { p: [66, 108], a: [0, 42], s: breath, r: fixed(-7) }
);
// Two sighs that rise and thin out, one after the other.
const sigh = (nm, size, from, p0, p1) =>
  layer(nm, [group(zed(size), stroke(blue, 2.8))], { p: moving([from, p0], [from + 40, p1]), r: fixed(8), o: moving([from, 0], [from + 12, 100], [from + 26, 100], [from + 40, 0]) }, 'sigh');

const animation = { v: '5.7.4', nm: 'sleeping nota', fr: 30, ip: 0, op: length, w: 160, h: 120, ddd: 0, assets: [], layers: [sigh('sigh 1', 9, 0, [108, 58], [120, 34]), sigh('sigh 2', 13, 26, [112, 52], [130, 18]), sheet] };

const out = JSON.stringify(animation);
writeFileSync(new URL('../src/motion/sleeping-nota.json', import.meta.url), out + '\n');
console.log(`sleeping-nota.json ${(out.length / 1024).toFixed(1)} KB`);
