import type { ReactNode } from 'react';

/** Totals as they stand at the foot of a page: one line, one number after the other. */
export function Totals({ items }: { items: { label: string; value: string; hint?: ReactNode }[] }) {
  return (
    <dl className="grid grid-cols-2 border-t-2 border-b border-print sm:grid-flow-col sm:auto-cols-fr sm:grid-cols-none">
      {items.map(({ label, value, hint }) => (
        <div key={label} className="border-rule py-3 pr-4 max-sm:odd:not-last:border-r max-sm:odd:last:col-span-2 max-sm:even:pl-4 max-sm:not-nth-[-n+2]:border-t sm:border-l sm:pl-4 sm:first:border-0 sm:first:pl-0">
          <dt className="type-label">{label}</dt>
          {/* An amount never breaks in the middle, so it is smaller on a phone. */}
          <dd className="type-figure text-[clamp(1.125rem,5vw,1.75rem)] leading-snug whitespace-nowrap">{value}</dd>
          {hint && <dd className="type-small text-soft">{hint}</dd>}
        </div>
      ))}
    </dl>
  );
}
