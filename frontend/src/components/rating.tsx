import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { count, decimal } from '@/lib/format';

function Star({ filled, className }: { filled: boolean; className?: string }) {
  return (
    <svg viewBox="0 0 20 20" aria-hidden className={cn('size-4', className)} fill={filled ? 'currentColor' : 'none'} stroke="currentColor" strokeWidth="1.4" strokeLinejoin="round">
      <path d="m10 1.8 2.5 5.3 5.8.8-4.2 4 1 5.8-5.1-2.8-5.1 2.8 1-5.8-4.2-4 5.8-.8z" />
    </svg>
  );
}

/** "4,6 (80)", or a note that nobody has reviewed yet. */
export function Rating({ average, total, className }: { average: number; total: number; className?: string }) {
  const { t } = useTranslation();
  if (total === 0) return <span className={cn('text-[0.9375rem] text-soft', className)}>{t('review.none')}</span>;
  return (
    <span className={cn('inline-flex items-baseline gap-1 whitespace-nowrap', className)}>
      <span className="sr-only">{t('review.average', { rating: decimal(average), count: total })}</span>
      <Star filled className="size-3.5 self-center text-print" />
      <span aria-hidden>
        <span className="type-figure text-[1.0625rem]">{decimal(average)}</span> <span className="text-[0.9375rem] text-soft">({count(total)})</span>
      </span>
    </span>
  );
}

export function Stars({ value, className }: { value: number; className?: string }) {
  const { t } = useTranslation();
  return (
    <span role="img" aria-label={t('review.stars', { count: value })} className={cn('inline-flex gap-0.5 text-print', className)}>
      {[1, 2, 3, 4, 5].map((n) => (
        <Star key={n} filled={n <= value} />
      ))}
    </span>
  );
}

/** Five radio buttons that look like stars. */
export function StarPicker({ value, onChange, label }: { value: number; onChange: (value: number) => void; label: string }) {
  const { t } = useTranslation();
  return (
    <fieldset>
      <legend className="mb-1 type-label">{label}</legend>
      <div className="-ml-1.5 flex">
        {[1, 2, 3, 4, 5].map((n) => (
          <label key={n} className={cn('grid size-12 place-items-center transition-transform duration-(--t-tap) active:scale-90 has-focus-visible:outline-3 has-focus-visible:outline-pen', n <= value ? 'text-pen' : 'text-rule-strong')}>
            <input type="radio" name="rating" value={n} checked={value === n} onChange={() => onChange(n)} className="sr-only" />
            <Star filled={n <= value} className="size-8" />
            <span className="sr-only">{t('review.stars', { count: n })}</span>
          </label>
        ))}
      </div>
    </fieldset>
  );
}
