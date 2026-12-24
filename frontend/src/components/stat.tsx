import type { ReactNode } from 'react';

/** A row of headline numbers. */
export function Stats({ items }: { items: { label: string; value: string; hint?: ReactNode }[] }) {
  return (
    <dl className="grid grid-cols-2 gap-3 lg:grid-cols-4">
      {items.map(({ label, value, hint }) => (
        <div key={label} className="rounded-2xl border bg-surface p-4">
          <dt className="text-sm text-ink-soft">{label}</dt>
          <dd className="mt-1 text-[clamp(1rem,4.6vw,1.5rem)] font-extrabold break-words">{value}</dd>
          {hint && <dd className="text-sm text-ink-soft">{hint}</dd>}
        </div>
      ))}
    </dl>
  );
}
