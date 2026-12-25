const middle = { x: 100, y: 122 };

/** A point on the dial, `turn` degrees after twelve. */
const at = (turn: number, r: number) => {
  const a = ((turn - 90) * Math.PI) / 180;
  return `${(middle.x + r * Math.cos(a)).toFixed(2)} ${(middle.y + r * Math.sin(a)).toFixed(2)}`;
};

/** The part of the dial the long hand crosses during the appointment. */
function slice(from: number, minutes: number, r: number) {
  const sweep = Math.min(359.9, minutes * 6);
  return `M${middle.x} ${middle.y}L${at(from * 6, r)}A${r} ${r} 0 ${sweep > 180 ? 1 : 0} 1 ${at(from * 6 + sweep, r)}Z`;
}

const turned = (degrees: number) => ({ transform: `rotate(${degrees}deg)`, transformOrigin: `${middle.x}px ${middle.y}px` });

interface Props {
  /** "09:00". Without it the hands stand at twelve. */
  time?: string;
  /** The length of the appointment. */
  minutes?: number;
}

/**
 * The object of the front page: an alarm clock that stands at the free hour, with
 * the length of the appointment as a slice of its dial. Drawn with gradients
 * only; blurring would cost more than it shows.
 */
export function Clock({ time = '12:00', minutes = 0 }: Props) {
  const [h, m] = time.split(':').map(Number);
  return (
    <svg viewBox="0 0 200 226" aria-hidden className="block overflow-visible">
      <defs>
        <linearGradient id="clock-body" x1="0.1" y1="0" x2="0.85" y2="1">
          <stop offset="0" stopColor="#ecff9a" />
          <stop offset="0.3" stopColor="#b9ee7c" />
          <stop offset="0.62" stopColor="#4fd6a0" />
          <stop offset="1" stopColor="#3fb0e4" />
        </linearGradient>
        <radialGradient id="clock-under" cx="0.44" cy="0.36" r="0.66">
          <stop offset="0.68" stopColor="#0a4650" stopOpacity="0" />
          <stop offset="1" stopColor="#0a4650" stopOpacity="0.62" />
        </radialGradient>
        <linearGradient id="clock-bell" x1="0.2" y1="0" x2="0.8" y2="1">
          <stop offset="0" stopColor="#f4ffc4" />
          <stop offset="0.45" stopColor="#c6ee62" />
          <stop offset="1" stopColor="#2fa883" />
        </linearGradient>
        <linearGradient id="clock-leg" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor="#1c7f80" />
          <stop offset="1" stopColor="#0b4a57" />
        </linearGradient>
        <linearGradient id="clock-rim" x1="0.3" y1="0" x2="0.6" y2="1">
          <stop offset="0" stopColor="#0a4650" stopOpacity="0.75" />
          <stop offset="0.55" stopColor="#0a4650" stopOpacity="0.22" />
          <stop offset="1" stopColor="#fff" stopOpacity="0.95" />
        </linearGradient>
        <radialGradient id="clock-face" cx="0.42" cy="0.3" r="0.8">
          <stop offset="0" stopColor="#fff" />
          <stop offset="0.6" stopColor="#f3fcf8" />
          <stop offset="1" stopColor="#bfe6e2" />
        </radialGradient>
        <linearGradient id="clock-slice" x1="0" y1="0" x2="1" y2="1">
          <stop offset="0" stopColor="#d8f26a" />
          <stop offset="1" stopColor="#36c78f" />
        </linearGradient>
        <linearGradient id="clock-hand" x1="0" y1="0" x2="1" y2="0">
          <stop offset="0" stopColor="#3a7f83" />
          <stop offset="0.4" stopColor="#0f3b3e" />
          <stop offset="1" stopColor="#082325" />
        </linearGradient>
        <radialGradient id="clock-hub" cx="0.35" cy="0.28" r="0.8">
          <stop offset="0" stopColor="#fbffe4" />
          <stop offset="0.45" stopColor="#d8f26a" />
          <stop offset="1" stopColor="#3aa877" />
        </radialGradient>
        <linearGradient id="clock-shine" x1="0.2" y1="0" x2="0.55" y2="1">
          <stop offset="0" stopColor="#fff" stopOpacity="0.95" />
          <stop offset="1" stopColor="#fff" stopOpacity="0" />
        </linearGradient>
        <radialGradient id="clock-shadow">
          <stop offset="0" stopColor="#0a4650" stopOpacity="0.5" />
          <stop offset="0.5" stopColor="#149272" stopOpacity="0.26" />
          <stop offset="1" stopColor="#4fd6a0" stopOpacity="0" />
        </radialGradient>
      </defs>
      <ellipse cx="104" cy="209" rx="84" ry="15" fill="url(#clock-shadow)" />
      {[-1, 1].map((side) => (
        <g key={side} transform={`translate(${middle.x} 0) scale(${side} 1)`}>
          <rect x="44" y="180" width="17" height="33" rx="8.5" transform="rotate(-32 52 196)" fill="url(#clock-leg)" />
          <g transform="rotate(38 46 48)">
            <rect x="42.5" y="44" width="7" height="20" rx="3" fill="url(#clock-leg)" />
            <path d="M17 50a29 29 0 0 1 58 0q0 5-6 5H23q-6 0-6-5z" fill="url(#clock-bell)" />
            <path d="M24 42a22 22 0 0 1 21-16q-13 5-15 17-1 4-4 3-3 0-2-4z" fill="#fff" opacity="0.8" />
          </g>
        </g>
      ))}
      <rect x="95" y="20" width="10" height="26" rx="5" fill="url(#clock-leg)" />
      <circle cx="100" cy="20" r="9.5" fill="url(#clock-hub)" />
      <circle cx={middle.x} cy={middle.y} r="82" fill="url(#clock-body)" />
      <circle cx={middle.x} cy={middle.y} r="82" fill="url(#clock-under)" />
      <path d="M31 106a71 71 0 0 1 54-54" fill="none" stroke="#fff" strokeWidth="7" strokeLinecap="round" opacity="0.88" />
      <circle cx="100" cy="49.5" r="3.6" fill="#fff" opacity="0.88" />
      <path d="M163 156a72 72 0 0 1-33 31" fill="none" stroke="#c9f6ff" strokeWidth="4" strokeLinecap="round" opacity="0.6" />
      <circle cx={middle.x} cy={middle.y} r="65" fill="url(#clock-rim)" />
      <circle cx={middle.x} cy={middle.y} r="60.5" fill="url(#clock-face)" />
      {minutes > 0 && (
        <g data-slice style={{ transformOrigin: `${middle.x}px ${middle.y}px` }}>
          <path d={slice(m, minutes, 47)} fill="#0a4650" opacity="0.16" transform="translate(1.5 3)" />
          <path d={slice(m, minutes, 47)} fill="url(#clock-slice)" stroke="#fff" strokeWidth="1.6" strokeLinejoin="round" />
        </g>
      )}
      {Array.from({ length: 12 }, (_, i) => (
        <path key={i} d={`M${at(i * 30, i % 3 ? 53.5 : 50)}L${at(i * 30, 55.5)}`} stroke="#0f3b3e" strokeWidth={i % 3 ? 2.4 : 4} strokeLinecap="round" opacity={i % 3 ? 0.45 : 0.9} />
      ))}
      <g data-hand="hour" style={turned((h % 12) * 30 + m / 2)}>
        <rect x="95" y="90" width="10" height="39" rx="5" fill="url(#clock-hand)" />
      </g>
      <g data-hand="minute" style={turned(m * 6)}>
        <rect x="96.8" y="76" width="6.4" height="54" rx="3.2" fill="url(#clock-hand)" />
      </g>
      <circle cx="101" cy="124.5" r="9" fill="#0a4650" opacity="0.28" />
      <circle cx={middle.x} cy={middle.y} r="8.5" fill="url(#clock-hub)" />
      {/* The glass over the dial. */}
      <path d="M45.5 117a55 55 0 0 1 43-49q8-1 3 4-24 12-34 40-3 14-8 15-4 0-4-10z" fill="url(#clock-shine)" />
    </svg>
  );
}
