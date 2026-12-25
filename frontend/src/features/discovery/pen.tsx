import type { Ref } from 'react';
import { cn } from '@/lib/cn';

/** Where the tip is in the drawing, as shares of its width and height. */
export const penTip: [number, number] = [0.024, 0.9625];

/** The ballpoint that writes the nota and then lies beside the hour. It leans far over, so that it does not cover the line above. */
export function Pen({ ref, className }: { ref?: Ref<SVGSVGElement>; className?: string }) {
  return (
    <svg ref={ref} viewBox="0 0 62 40" aria-hidden className={cn('pointer-events-none w-14 shrink-0', className)}>
      <g transform="translate(1.5 38.5) rotate(60)">
        <path d="M0 0-1.3-3.4h2.6z" className="fill-ink" />
        <path d="M-1.6-3.4h3.2L4-13.2h-8z" className="fill-rule-strong" />
        <path d="M-4-24.2h8v11h-8z" className="fill-print" />
        <path d="M-4-24.2h8v-37a4 4 0 0 0-8 0z" className="fill-pen" />
        <path d="M-1.9-28v-31" strokeWidth="1.3" strokeLinecap="round" fill="none" className="stroke-on-pen opacity-45" />
        <path d="M4-59.5h2.7a1 1 0 0 1 1 1v15.7a1.1 1.1 0 0 1-2.2 0v-13.4H4z" className="fill-print" />
      </g>
    </svg>
  );
}
