import { cn } from '@/lib/cn';
import { formatDate, parseDate } from '@/lib/format';

/** A sheet of the wall calendar: weekday, big number, month. Sundays are red, as printed calendars have them. */
export function CalendarLeaf({ date, size = 'md', className }: { date: string; size?: 'sm' | 'md' | 'lg'; className?: string }) {
  const day = parseDate(date);
  const sunday = day.getUTCDay() === 0;
  return (
    <div
      className={cn(
        'grid shrink-0 content-start self-start overflow-hidden rounded-lg border bg-surface text-center shadow-sheet',
        { sm: 'w-14', md: 'w-18', lg: 'w-28 rounded-xl' }[size],
        className
      )}
    >
      <span aria-hidden className={cn('font-semibold text-white', sunday ? 'bg-[#bd2d19]' : 'bg-[#0b6b62]', { sm: 'py-0.5 text-[0.65rem]', md: 'py-1 text-xs', lg: 'py-1.5 text-sm' }[size])}>
        {formatDate(date, 'weekday')}
      </span>
      <span aria-hidden className={cn('font-numeral leading-none', sunday ? 'text-holiday' : 'text-ink', { sm: 'pt-1.5 text-2xl', md: 'pt-2 text-4xl', lg: 'pt-3 text-6xl' }[size])}>
        {day.getUTCDate()}
      </span>
      <span aria-hidden className={cn('text-ink-soft', { sm: 'pb-1 text-[0.65rem]', md: 'pt-0.5 pb-1.5 text-xs', lg: 'pt-1 pb-2.5 text-sm' }[size])}>
        {formatDate(date, 'month')}
      </span>
      <span className="sr-only">{formatDate(date, 'full')}</span>
    </div>
  );
}
