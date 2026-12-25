import { Tabs as Radix } from 'radix-ui';
import type { ComponentProps, ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import type { Schemas } from '@/api/client';
import { cn } from '@/lib/cn';
import { count } from '@/lib/format';
import { Button } from './button';

/** A heading, a strong line, and what belongs to it. The page itself is the paper, so there is no box. */
export function Section({ title, action, level: Heading = 'h2', className, children, ...props }: Omit<ComponentProps<'section'>, 'title'> & { title?: ReactNode; action?: ReactNode; level?: 'h2' | 'h3' }) {
  return (
    <section className={cn('grid content-start gap-4', className)} {...props}>
      {title !== undefined && (
        <div className="flex flex-wrap items-end justify-between gap-x-6 gap-y-1 border-b-2 border-print pb-2.5">
          <Heading className="type-heading">{title}</Heading>
          {action}
        </div>
      )}
      {children}
    </section>
  );
}

/** Something to look up, quieter than what people came for. */
export function Detail({ title, children }: { title: ReactNode; children: ReactNode }) {
  return (
    <section>
      <h2 className="border-b pb-1.5 font-bold text-print">{title}</h2>
      <div className="pt-2">{children}</div>
    </section>
  );
}

export function PageHeader({ title, children, back, action, className }: { title: ReactNode; children?: ReactNode; back?: { to: string; label: string }; action?: ReactNode; className?: string }) {
  return (
    <header className={cn('mb-8 flex flex-wrap items-start justify-between gap-x-8 gap-y-4', className)}>
      <div className="min-w-0">
        {back && (
          <Link to={back.to} viewTransition className="link mb-2 inline-flex min-h-8 items-center type-small">
            {back.label}
          </Link>
        )}
        <h1 className="type-title">{title}</h1>
        {children && <div className="measure mt-2 text-soft">{children}</div>}
      </div>
      {action && <div className="flex flex-wrap items-center gap-x-5 gap-y-2">{action}</div>}
    </header>
  );
}

/** Lines of the form: a printed label and what was filled in. Empty values are left out. */
export function Facts({ items, className }: { items: [ReactNode, ReactNode][]; className?: string }) {
  return (
    <dl className={cn('grid', className)}>
      {items
        .filter(([, value]) => value !== undefined && value !== null && value !== '' && value !== false)
        .map(([label, value], i) => (
          <div key={i} className="grid grid-cols-[minmax(6.5rem,32%)_1fr] gap-x-4 border-b py-2.5 last:border-0">
            <dt className="type-label pt-[0.15rem]">{label}</dt>
            <dd>{value}</dd>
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
    <nav aria-label={t('common.pages')} className="mt-6 flex flex-wrap items-center justify-between gap-4">
      <p aria-live="polite" className="text-soft">
        {t('common.pageOf', { page: count(meta.page), pages: count(pages) })}
      </p>
      <div className="flex gap-3">
        <Button variant="secondary" size="sm" aria-label={t('common.previousPage')} disabled={meta.page <= 1} onClick={() => onPage(meta.page - 1)}>
          {t('common.previous')}
        </Button>
        <Button variant="secondary" size="sm" aria-label={t('common.nextPage')} disabled={meta.page >= pages} onClick={() => onPage(meta.page + 1)}>
          {t('common.next')}
        </Button>
      </div>
    </nav>
  );
}

export interface Column<T> {
  header: string;
  cell: (row: T) => ReactNode;
  /** Numbers line up on the right. */
  numeric?: boolean;
  /** The subject of the row: on a phone it stands on top, without its label. */
  subject?: boolean;
  /** Where there is too little room, the value stands without its label: a name, a price, a state. */
  plain?: boolean;
}

/** The item lines of a receipt. Where the table has too little room, every row becomes a small form of its own. */
export function DataTable<T>({ caption, columns, rows, rowKey }: { caption: string; columns: Column<T>[]; rows: T[]; rowKey: (row: T) => string | number }) {
  return (
    <div data-columns={columns.length > 5 ? 'many' : 'few'} className="@container -mx-1.5 overflow-x-auto px-1.5">
      <table className="w-full border-collapse border-t-2 border-print text-left stacked:block">
        <caption className="sr-only">{caption}</caption>
        <thead className="stacked:sr-only">
          <tr className="border-b">
            {columns.map((c) => (
              <th key={c.header} scope="col" className={cn('type-label py-2.5 pr-5 whitespace-nowrap last:pr-0', c.numeric && 'text-right')}>
                {c.header}
              </th>
            ))}
          </tr>
        </thead>
        <tbody className="stacked:block">
          {rows.map((row) => (
            <tr key={rowKey(row)} className="border-b hover:bg-tint stacked:flex stacked:flex-wrap stacked:items-baseline stacked:gap-x-4 stacked:gap-y-0.5 stacked:py-3.5">
              {columns.map((c, i) => {
                const subject = c.subject ?? i === 0;
                return (
                  <td
                    key={c.header}
                    className={cn(
                      'py-3 pr-5 align-top wrap-break-word last:pr-0 stacked:p-0 stacked:wrap-anywhere',
                      c.numeric && 'type-figure text-right text-[1.0625rem] whitespace-nowrap stacked:text-left',
                      subject && 'min-w-40 stacked:order-1 stacked:min-w-0',
                      subject && (c.plain ? 'stacked:basis-[calc(100%-8.5rem)]' : 'stacked:w-full stacked:pb-1'),
                      !subject && (c.plain && c.numeric ? 'stacked:order-2 stacked:w-[7.5rem] stacked:text-right' : 'stacked:order-3'),
                      !subject && !c.plain && 'stacked:grid stacked:w-full stacked:grid-cols-[7rem_1fr] stacked:gap-3'
                    )}
                  >
                    {!subject && <span className={cn('type-label hidden pt-[0.15rem]', c.plain ? 'stacked:sr-only' : 'stacked:block')}>{c.header}</span>}
                    <div className="min-w-0">{c.cell(row)}</div>
                  </td>
                );
              })}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/** The tabs of a register. The chosen one is underlined by hand; the line below them belongs to what they open. */
export function Tabs({ value, onChange, options, label, children }: { value: string; onChange: (value: string) => void; options: { value: string; label: ReactNode }[]; label: string; children: ReactNode }) {
  return (
    <Radix.Root value={value} onValueChange={onChange} activationMode="manual">
      <Radix.List aria-label={label} className="relative flex gap-7 overflow-x-auto">
        {options.map((o) => (
          <Radix.Trigger
            key={o.value}
            value={o.value}
            className="relative min-h-11 font-bold whitespace-nowrap text-soft after:absolute after:inset-x-0 after:bottom-0 after:h-1 after:origin-left after:scale-x-0 after:bg-pen after:transition-transform after:duration-(--t-state) after:ease-arrive hover:text-ink focus-visible:-outline-offset-3 data-[state=active]:text-pen data-[state=active]:after:scale-x-100"
          >
            {o.label}
          </Radix.Trigger>
        ))}
      </Radix.List>
      <Radix.Content value={value} className="outline-offset-4">
        {children}
      </Radix.Content>
    </Radix.Root>
  );
}
