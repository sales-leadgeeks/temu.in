import type { ReactNode } from 'react';
import { cn } from '@/lib/cn';

export type MarkKind = 'tick' | 'empty' | 'cross' | 'dash';

/** A box of the form: ticked, still empty, crossed out, or left out with a line. */
export function Mark({ kind, className }: { kind: MarkKind; className?: string }) {
  return (
    <svg viewBox="0 0 18 18" className={cn('size-[1.05em] shrink-0', className)} fill="none" stroke="currentColor" strokeWidth="1.6" aria-hidden>
      <rect x="1.3" y="1.3" width="15.4" height="15.4" />
      {kind === 'tick' && <path key="tick" pathLength="1" d="M4.4 9.4 8 13.2l6.2-9" strokeWidth="2.6" className="ticked" />}
      {kind === 'cross' && <path d="m4.8 4.8 8.4 8.4m0-8.4-8.4 8.4" strokeWidth="2" />}
      {kind === 'dash' && <path d="M4.6 9h8.8" strokeWidth="2.2" />}
    </svg>
  );
}

const states = {
  /** The normal case: quiet. */
  good: { mark: 'tick', style: 'text-print' },
  brand: { mark: 'tick', style: 'text-pen' },
  neutral: { mark: 'dash', style: 'text-soft' },
  bad: { mark: 'cross', style: 'text-num' },
  /** The only one with a highlighter: somebody has to do something. */
  wait: { mark: 'empty', style: 'bg-mark px-1.5 -mx-1.5 text-ink' }
} as const satisfies Record<string, { mark: MarkKind; style: string }>;
export type Tone = keyof typeof states;

export function Status({ tone = 'neutral', children, className }: { tone?: Tone; children: ReactNode; className?: string }) {
  const { mark, style } = states[tone];
  return (
    <span className={cn('inline-flex items-center gap-1.5 text-[0.9375rem] font-[560] whitespace-nowrap', style, className)}>
      <Mark kind={mark} />
      {children}
    </span>
  );
}
