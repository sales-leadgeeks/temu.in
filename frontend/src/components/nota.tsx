import { useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';

export type Copy = 'white' | 'pink' | 'yellow';

/** The number of a booking, as the numbering machine stamps it. */
export const bookingNumber = (id: number) => String(id).padStart(6, '0');

export function BookingNumber({ id, className }: { id: number; className?: string }) {
  const { t } = useTranslation();
  return (
    <span className={cn('leading-none whitespace-nowrap', className)}>
      <span className="type-label mr-1.5">{t('nota.number')}</span>
      <span className="type-number text-[1.25em]">{bookingNumber(id)}</span>
    </span>
  );
}

interface NotaProps {
  title: ReactNode;
  /** The heading level of the title, or none when the page has said it already. */
  heading?: 'h1' | 'h2' | 'h3';
  id?: number;
  /** How many copies show under this one. While somebody fills it in there is one sheet; the others appear when the booking exists. */
  copies?: 0 | 1 | 2;
  copy?: Copy;
  /** Plays the signature once: the stamp, and the copies part. */
  signing?: boolean;
  className?: string;
  children: ReactNode;
  footer?: ReactNode;
  /** The name under which it travels from one page to the next. */
  travels?: string;
}

const under: Record<Copy, [Copy, Copy]> = { white: ['pink', 'yellow'], pink: ['white', 'yellow'], yellow: ['pink', 'white'] };

/** One booking on the form everybody gets a copy of. The only thing on a page that has a frame. */
export function Nota({ title, heading: Heading = 'h2', id, copies = 0, copy = 'white', signing, className, children, footer, travels }: NotaProps) {
  return (
    // The room for the copies belongs to it, so that they travel along.
    <div className={cn('[--hand:min(3rem,5vw)]', copies === 1 && 'pr-2 pb-2', copies === 2 && 'pr-4 pb-4', signing && 'signing', className)} style={travels ? { viewTransitionName: travels } : undefined}>
      <div className="relative">
        {copies > 1 && <div aria-hidden data-copy={under[copy][1]} className="absolute inset-0 translate-x-4 translate-y-4 border-[1.5px] border-print bg-tint" />}
        {copies > 0 && <div aria-hidden data-copy={under[copy][0]} className="nota-under absolute inset-0 translate-x-2 translate-y-2 border-[1.5px] border-print bg-tint" />}
        <div data-copy={copy} className="nota-sheet relative border-[1.5px] border-print bg-raised text-ink">
          <div className="flex flex-wrap items-baseline justify-between gap-x-5 border-b-3 border-double border-print px-4 pt-3.5 pb-2.5 sm:px-5">
            <Heading className="text-[1.1875rem] leading-tight font-bold tracking-tight font-stretch-[108%] text-print">{title}</Heading>
            {id !== undefined && <BookingNumber id={id} />}
          </div>
          {children}
          {footer && <div className="border-t-2 border-print p-4 sm:px-5">{footer}</div>}
        </div>
      </div>
    </div>
  );
}

export function NotaLines({ children, className }: { children: ReactNode; className?: string }) {
  return <dl className={className}>{children}</dl>;
}

/** A line: the printed label, and what somebody filled in. A new value is written, not swapped. */
export function NotaLine({ label, value, total, note, action, className }: { label: ReactNode; value?: ReactNode; total?: boolean; note?: ReactNode; /** To change what is written here. */ action?: ReactNode; className?: string }) {
  const text = typeof value === 'string' ? value : undefined;
  // What stands there from the start is not written again.
  const [first] = useState(text);
  return (
    <div className={cn('grid min-h-12 grid-cols-[6.5rem_1fr] border-b last:border-b-0 sm:grid-cols-[8.5rem_1fr]', total && 'border-t-2 border-print', className)}>
      <dt className={cn('type-label border-r px-4 py-3 sm:px-5', total && 'pt-4')}>{label}</dt>
      <dd className="flex items-start justify-between gap-3 px-4 py-2.5 font-medium text-pen sm:px-5">
        <div className="min-w-0 flex-1">
          <span key={text} className={cn('block whitespace-pre-line', total && 'type-figure text-[1.625rem] leading-snug', text && text !== first && 'written')}>
            {value}
          </span>
          {note && <span className="block type-small font-normal text-soft">{note}</span>}
        </div>
        {action}
      </dd>
    </div>
  );
}

/** Pressed onto the sheet by hand. Whoever cannot see it reads the same in the lines. */
export function Stamp({ text }: { text: string }) {
  return (
    <div
      aria-hidden
      data-text={text}
      className="nota-stamp pointer-events-none absolute right-3 bottom-3 rotate-[-8deg] border-3 border-current px-2.5 py-1 text-xl leading-none font-extrabold tracking-wide text-pen opacity-85 outline-1 outline-offset-3 outline-current font-stretch-[112%] before:content-[attr(data-text)] sm:right-5 sm:bottom-3.5 sm:px-3 sm:text-2xl"
    />
  );
}
