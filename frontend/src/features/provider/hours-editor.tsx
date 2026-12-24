import { Plus, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { Schemas } from '@/api/client';
import { Button } from '@/components/ui/button';
import { TimeSelect } from '@/components/ui/form';
import { cn } from '@/lib/cn';
import { formatDate } from '@/lib/format';

type Window = Schemas['OpeningHours'];

/** Monday first, as people plan a week. */
const week = [1, 2, 3, 4, 5, 6, 0];

const minutes = (clock: string) => (clock === '24:00' ? 24 * 60 : Number(clock.slice(0, 2)) * 60 + Number(clock.slice(3, 5)));

/** What is wrong with a day, or nothing. */
function dayProblem(windows: Window[]): 'order' | 'overlap' | 'incomplete' | null {
  if (windows.some((w) => !w.start_time || !w.end_time)) return 'incomplete';
  if (windows.some((w) => minutes(w.start_time) >= minutes(w.end_time))) return 'order';
  const sorted = [...windows].sort((a, b) => minutes(a.start_time) - minutes(b.start_time));
  return sorted.some((w, i) => i > 0 && minutes(w.start_time) < minutes(sorted[i - 1].end_time)) ? 'overlap' : null;
}

export function HoursEditor({ initial, busy, onSave }: { initial: Window[]; busy: boolean; onSave: (hours: Window[]) => void }) {
  const { t } = useTranslation();
  const [hours, setHours] = useState(initial);
  const ofDay = (day: number) => hours.map((w, index) => ({ w, index })).filter(({ w }) => w.day_of_week === day);
  const change = (index: number, part: Partial<Window>) => setHours((all) => all.map((w, i) => (i === index ? { ...w, ...part } : w)));
  const add = (day: number) => {
    const last = ofDay(day).at(-1)?.w;
    setHours((all) => [...all, last ? { day_of_week: day, start_time: last.end_time === '24:00' ? '' : last.end_time, end_time: '' } : { day_of_week: day, start_time: '09:00', end_time: '17:00' }]);
  };
  const problems = week.map((day) => dayProblem(ofDay(day).map(({ w }) => w)));
  const changed = JSON.stringify(hours) !== JSON.stringify(initial);
  return (
    <form
      className="grid gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        onSave(hours);
      }}
    >
      <ul className="divide-y">
        {week.map((day, position) => {
          const name = formatDate(`2023-01-0${day + 1}`, 'weekday');
          const windows = ofDay(day);
          return (
            <li key={day} className="grid gap-2 py-3 sm:grid-cols-[7rem_1fr] sm:items-start">
              <h3 className={cn('pt-2 font-semibold', day === 0 && 'text-holiday')}>{name}</h3>
              <div className="grid gap-2">
                {windows.length === 0 && <p className="pt-2 text-ink-soft">{t('discovery.closed')}</p>}
                {windows.map(({ w, index }) => (
                  <div key={index} className="flex items-center gap-2">
                    <TimeSelect
                      className="w-auto min-w-0 flex-1 tabular-nums sm:flex-none"
                      aria-label={t('provider.opens', { day: name })}
                      value={w.start_time}
                      onChange={(e) => change(index, { start_time: e.target.value })}
                    />
                    <span aria-hidden>–</span>
                    <TimeSelect
                      endOfDay
                      className="w-auto min-w-0 flex-1 tabular-nums sm:flex-none"
                      aria-label={t('provider.closes', { day: name })}
                      value={w.end_time}
                      onChange={(e) => change(index, { end_time: e.target.value })}
                    />
                    <Button variant="dangerQuiet" size="icon" aria-label={t('provider.removeHours', { day: name })} onClick={() => setHours((all) => all.filter((_, i) => i !== index))}>
                      <Trash2 aria-hidden />
                    </Button>
                  </div>
                ))}
                {problems[position] && (
                  <p role="alert" className="text-sm font-medium text-holiday">
                    {t(`provider.hoursProblem.${problems[position]}`)}
                  </p>
                )}
                <Button variant="quiet" size="sm" className="justify-self-start" onClick={() => add(day)}>
                  <Plus aria-hidden />
                  {t('provider.addHours')}
                  <span className="sr-only">{name}</span>
                </Button>
              </div>
            </li>
          );
        })}
      </ul>
      <div className="flex flex-wrap gap-2">
        <Button type="submit" busy={busy} disabled={!changed || problems.some(Boolean)}>
          {t('common.save')}
        </Button>
        {ofDay(1).length > 0 && (
          <Button variant="secondary" onClick={() => setHours((all) => [...all.filter((w) => ![2, 3, 4, 5].includes(w.day_of_week)), ...[2, 3, 4, 5].flatMap((day) => ofDay(1).map(({ w }) => ({ ...w, day_of_week: day })))])}>
            {t('provider.copyMonday')}
          </Button>
        )}
      </div>
    </form>
  );
}
