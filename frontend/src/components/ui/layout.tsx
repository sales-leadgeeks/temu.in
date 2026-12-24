import { ChevronLeft, ChevronRight } from 'lucide-react';
import { Tabs as Radix } from 'radix-ui';
import type { ComponentProps, ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import type { Schemas } from '@/api/client';
import { cn } from '@/lib/cn';
import { count } from '@/lib/format';
import { Button } from './button';

export function Card({ className, ...props }: ComponentProps<'section'>) {
  return <section className={cn('rounded-2xl border bg-surface p-4 sm:p-6', className)} {...props} />;
}

export function PageHeader({ title, children, back, action }: { title: ReactNode; children?: ReactNode; back?: { to: string; label: string }; action?: ReactNode }) {
  return (
    <header className="mb-6 flex flex-wrap items-end justify-between gap-x-6 gap-y-3">
      <div className="min-w-0">
        {back && (
          <Link to={back.to} className="mb-2 -ml-1 inline-flex min-h-8 items-center gap-1 text-sm font-semibold text-brand hover:underline">
            <ChevronLeft className="size-4" aria-hidden />
            {back.label}
          </Link>
        )}
        <h1 className="text-2xl font-extrabold tracking-tight sm:text-3xl">{title}</h1>
        {children && <div className="mt-1 text-ink-soft">{children}</div>}
      </div>
      {action && <div className="flex flex-wrap gap-2">{action}</div>}
    </header>
  );
}

/** Label and value pairs. Empty values are left out. */
export function Facts({ items, className }: { items: [ReactNode, ReactNode][]; className?: string }) {
  return (
    <dl className={cn('grid gap-x-6 gap-y-3 sm:grid-cols-[auto_1fr]', className)}>
      {items
        .filter(([, value]) => value !== undefined && value !== null && value !== '' && value !== false)
        .map(([label, value], i) => (
          <div key={i} className="contents">
            <dt className="text-sm text-ink-soft sm:pt-0.5">{label}</dt>
            <dd className="-mt-2.5 font-medium break-words sm:mt-0">{value}</dd>
          </div>
        ))}
    </dl>
  );
}

export function Pagination({ meta, onPage }: { meta: Schemas['Pagination']; onPage: (page: number) => void }) {
  const { t } = useTranslation();
  const pages = Math.max(1, Math.ceil(meta.total / meta.limit));
  if (pages === 1) return null;
  return (
    <nav aria-label={t('common.pages')} className="mt-6 flex items-center justify-center gap-3">
      <Button variant="secondary" size="icon" aria-label={t('common.previousPage')} disabled={meta.page <= 1} onClick={() => onPage(meta.page - 1)}>
        <ChevronLeft aria-hidden />
      </Button>
      <p className="min-w-28 text-center text-sm" aria-live="polite">
        {t('common.pageOf', { page: count(meta.page), pages: count(pages) })}
      </p>
      <Button variant="secondary" size="icon" aria-label={t('common.nextPage')} disabled={meta.page >= pages} onClick={() => onPage(meta.page + 1)}>
        <ChevronRight aria-hidden />
      </Button>
    </nav>
  );
}

interface Column<T> {
  header: string;
  cell: (row: T) => ReactNode;
  /** Numbers line up on the right. */
  numeric?: boolean;
}

/** A table on wide screens; on phones every row becomes a block with labels. */
export function DataTable<T>({ caption, columns, rows, rowKey }: { caption: string; columns: Column<T>[]; rows: T[]; rowKey: (row: T) => string | number }) {
  return (
    <div className="overflow-hidden rounded-2xl border bg-surface">
      <table className="w-full border-collapse text-left text-[0.95rem] max-md:block">
        <caption className="sr-only">{caption}</caption>
        <thead className="max-md:sr-only">
          <tr className="border-b bg-sunken text-sm">
            {columns.map((c) => (
              <th key={c.header} scope="col" className={cn('px-4 py-3 font-semibold', c.numeric && 'text-right')}>
                {c.header}
              </th>
            ))}
          </tr>
        </thead>
        <tbody className="max-md:block">
          {rows.map((row) => (
            <tr key={rowKey(row)} className="border-b last:border-0 max-md:grid max-md:gap-1.5 max-md:p-4">
              {columns.map((c) => (
                <td key={c.header} className={cn('px-4 py-3 align-top max-md:grid max-md:grid-cols-[7.5rem_1fr] max-md:gap-3 max-md:p-0', c.numeric && 'tabular-nums md:text-right')}>
                  <span aria-hidden className="text-sm text-ink-soft md:hidden">
                    {c.header}
                  </span>
                  <div className="min-w-0 break-words">{c.cell(row)}</div>
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export function Tabs({ value, onChange, options, label, children }: { value: string; onChange: (value: string) => void; options: { value: string; label: ReactNode }[]; label: string; children: ReactNode }) {
  return (
    <Radix.Root value={value} onValueChange={onChange} activationMode="manual">
      <Radix.List aria-label={label} className="mb-5 flex gap-1 relative overflow-x-auto rounded-xl bg-sunken p-1">
        {options.map((o) => (
          <Radix.Trigger
            key={o.value}
            value={o.value}
            className="min-h-10 flex-1 rounded-lg px-4 text-[0.95rem] font-semibold whitespace-nowrap text-ink-soft hover:text-ink data-[state=active]:bg-surface data-[state=active]:text-ink data-[state=active]:shadow-sheet"
          >
            {o.label}
          </Radix.Trigger>
        ))}
      </Radix.List>
      <Radix.Content value={value}>{children}</Radix.Content>
    </Radix.Root>
  );
}

const badgeTones = {
  neutral: 'bg-sunken text-ink',
  good: 'bg-leaf-soft text-leaf',
  wait: 'bg-sun-soft text-sun-ink',
  bad: 'bg-holiday-soft text-holiday',
  brand: 'bg-brand-soft text-brand'
};
export type BadgeTone = keyof typeof badgeTones;

export function Badge({ tone = 'neutral', children }: { tone?: BadgeTone; children: ReactNode }) {
  return <span className={cn('inline-flex items-center rounded-md px-2 py-0.5 text-sm font-semibold whitespace-nowrap', badgeTones[tone])}>{children}</span>;
}
