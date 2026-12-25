import type { ReactNode } from 'react';
import { cn } from '@/lib/cn';

export type MarkKind = 'tick' | 'empty' | 'cross' | 'dash';

/** A box of the form: ticked, still empty, crossed out, or left out with a line. `drawn` is for a tick somebody has just made. */
export function Mark({ kind, drawn, className }: { kind: MarkKind; drawn?: boolean; className?: string }) {
  return (
    <svg viewBox="0 0 18 18" className={cn('size-[1.05em] shrink-0', className)} fill="none" stroke="currentColor" strokeWidth="1.6" aria-hidden>
      <rect x="1.3" y="1.3" width="15.4" height="15.4" />
      {kind === 'tick' && <path pathLength="1" d="M4.4 9.4 8 13.2l6.2-9" strokeWidth="2.6" className={cn(drawn && 'ticked')} />}
      {kind === 'cross' && <path d="m4.8 4.8 8.4 8.4m0-8.4-8.4 8.4" strokeWidth="2" />}
      {kind === 'dash' && <path d="M4.6 9h8.8" strokeWidth="2.2" />}
    </svg>
  );
}

/** One of several. Round, because the others are left out when it is chosen. */
export function Dot({ on, className }: { on: boolean; className?: string }) {
  return (
    <svg viewBox="0 0 18 18" className={cn('size-[1.05em] shrink-0', className)} fill="none" stroke="currentColor" strokeWidth="1.6" aria-hidden>
      <circle cx="9" cy="9" r="7.7" />
      {on && <circle cx="9" cy="9" r="4" fill="currentColor" stroke="none" />}
    </svg>
  );
}

const states = {
  good: { mark: 'tick', style: 'text-print', plain: 'text-soft' },
  neutral: { mark: 'dash', style: 'text-soft', plain: 'text-soft' },
  /** Not over yet, but nobody who reads this has to do anything. */
  open: { mark: 'empty', style: 'text-ink', plain: 'font-medium text-ink' },
  bad: { mark: 'cross', style: 'text-num', plain: 'text-num font-bold' },
  /** The only one with a highlighter: the reader has to do something. */
  wait: { mark: 'empty', style: 'bg-mark px-1.5 -mx-1.5 text-ink', plain: 'bg-mark px-1.5 -mx-1.5 text-ink font-bold' }
} as const satisfies Record<string, { mark: MarkKind; style: string; plain: string }>;
export type Tone = keyof typeof states;

/**
 * On a nota a state is a box and a word. In a list (`plain`) it is only the
 * word, so that a column of normal cases stays quiet and the exception is seen.
 */
export function Status({ tone = 'neutral', plain, children, className }: { tone?: Tone; plain?: boolean; children: ReactNode; className?: string }) {
  const state = states[tone];
  return (
    <span className={cn('inline-flex items-center gap-1.5 whitespace-nowrap', plain ? state.plain : cn('type-small font-medium', state.style), className)}>
      {!plain && <Mark kind={state.mark} />}
      {children}
    </span>
  );
}
