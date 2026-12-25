import { cn } from '@/lib/cn';
import { formatDate, parseDate } from '@/lib/format';

const isSunday = (date: string) => parseDate(date).getUTCDay() === 0;

/** The day in the first column of a row. Sundays are red, as on every calendar. */
export function DateCell({ date, time, className }: { date: string; time?: string; className?: string }) {
  return (
    <div className={cn('w-20 shrink-0 border-r pr-3 sm:w-24', className)}>
      <div aria-hidden className={cn('type-label', isSunday(date) && 'text-num')}>
        {formatDate(date, 'weekdayShort')}
      </div>
      <div aria-hidden className={cn('type-figure text-[1.625rem] leading-tight', isSunday(date) && 'text-num')}>
        {parseDate(date).getUTCDate()} <span className="text-[1.0625rem]">{formatDate(date, 'month')}</span>
      </div>
      <span className="sr-only">{formatDate(date, 'full')}</span>
      {time && <div className="type-figure text-[1.0625rem] text-soft">{time}</div>}
    </div>
  );
}

/** The day and the hours of one booking, as large as they matter. */
export function DateTimeCells({ date, start, end, zone, label }: { date: string; start: string; end: string; zone: string; label: string }) {
  return (
    <div className="grid grid-cols-[6.5rem_1fr] border-b sm:grid-cols-[8.5rem_1fr]">
      <div className="border-r px-4 py-4 sm:px-5">
        <div className={cn('type-label', isSunday(date) && 'text-num')}>{formatDate(date, 'weekday')}</div>
        <div className={cn('text-[4.5rem] leading-[0.9] font-[740] tracking-tight font-stretch-[78%]', isSunday(date) ? 'text-num' : 'text-pen')}>{parseDate(date).getUTCDate()}</div>
        <div className="type-label pt-1">{formatDate(date, 'monthYear')}</div>
      </div>
      <div className="px-4 py-4 sm:px-5">
        <div className="type-label">{label}</div>
        <div className="type-figure text-[clamp(1.75rem,1rem+3.6vw,2.75rem)] leading-tight text-pen">
          {`${start}–${end} `}
          <span className="block text-base font-normal text-soft font-stretch-[100%]">{zone}</span>
        </div>
      </div>
    </div>
  );
}
