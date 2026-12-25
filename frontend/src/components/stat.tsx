import type { ReactNode } from 'react';
import { cn } from '@/lib/cn';

/** A row of headline numbers. */
export function Stats({ items }: { items: { label: string; value: string; hint?: ReactNode }[] }) {
  return (
    <dl className="grid grid-cols-2 gap-3 lg:grid-cols-4">
      {items.map(({ label, value, hint }) => (
        <div key={label} className="rounded-2xl border bg-surface p-4">
          <dt className="text-sm text-ink-soft">{label}</dt>
          {/* An amount never breaks in the middle, so a long one is smaller on a phone. */}
          <dd className={cn('mt-1 font-extrabold whitespace-nowrap', value.length > 10 ? 'text-[clamp(0.875rem,3.8vw,1.5rem)]' : 'text-[clamp(1rem,4.6vw,1.5rem)]')}>{value}</dd>
          {hint && <dd className="text-sm text-ink-soft">{hint}</dd>}
        </div>
      ))}
    </dl>
  );
}
