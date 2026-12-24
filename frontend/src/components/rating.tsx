import { Star } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { count, decimal } from '@/lib/format';

/** "4,6 (80)", or a note that nobody has reviewed yet. */
export function Rating({ average, total, className }: { average: number; total: number; className?: string }) {
  const { t } = useTranslation();
  if (total === 0) return <span className={cn('text-sm text-ink-soft', className)}>{t('review.none')}</span>;
  return (
    <span className={cn('inline-flex items-center gap-1 text-sm font-semibold', className)}>
      <Star className="size-4 fill-sun text-sun" aria-hidden />
      <span className="sr-only">{t('review.average', { rating: decimal(average), count: total })}</span>
      <span aria-hidden>
        {decimal(average)} <span className="font-normal text-ink-soft">({count(total)})</span>
      </span>
    </span>
  );
}

export function Stars({ value, className }: { value: number; className?: string }) {
  const { t } = useTranslation();
  return (
    <span role="img" aria-label={t('review.stars', { count: value })} className={cn('inline-flex', className)}>
      {[1, 2, 3, 4, 5].map((n) => (
        <Star key={n} aria-hidden className={cn('size-4', n <= value ? 'fill-sun text-sun' : 'text-line-strong')} />
      ))}
    </span>
  );
}

/** Five radio buttons that look like stars. */
export function StarPicker({ value, onChange, label }: { value: number; onChange: (value: number) => void; label: string }) {
  const { t } = useTranslation();
  return (
    <fieldset>
      <legend className="mb-1 text-sm font-semibold">{label}</legend>
      <div className="flex">
        {[1, 2, 3, 4, 5].map((n) => (
          <label key={n} className="cursor-pointer rounded-lg p-1.5 has-focus-visible:outline-3 has-focus-visible:outline-brand">
            <input type="radio" name="rating" value={n} checked={value === n} onChange={() => onChange(n)} className="sr-only" />
            <Star aria-hidden className={cn('size-8', n <= value ? 'fill-sun text-sun' : 'text-line-strong')} />
            <span className="sr-only">{t('review.stars', { count: n })}</span>
          </label>
        ))}
      </div>
    </fieldset>
  );
}
