import { useTranslation } from 'react-i18next';
import { useSearchParams } from 'react-router';
import { Field, Input, Select } from '@/components/ui/form';
import { addDays, today } from '@/lib/format';

const presets = [7, 30, 90, 365] as const;

export interface Period {
  from: string;
  to: string;
}

/** The period in the address, by default the last 30 days. */
export function usePeriod(timeZone?: string): { period: Period; days: number | null; set: (changes: Record<string, string>) => void } {
  const [params, setParams] = useSearchParams();
  const now = today(timeZone);
  const from = params.get('from');
  const to = params.get('to');
  const days = from && to ? null : (presets.find((p) => p === Number(params.get('days'))) ?? 30);
  return {
    period: days ? { from: addDays(now, 1 - days), to: now } : { from: from!, to: to! },
    days,
    set: (changes) => setParams(changes, { replace: true })
  };
}

export function PeriodPicker({ timeZone }: { timeZone?: string }) {
  const { t } = useTranslation();
  const { period, days, set } = usePeriod(timeZone);
  return (
    <div className="mb-8 flex flex-wrap items-end gap-4">
      <Field label={t('chart.period')}>
        {(p) => (
          <Select {...p} value={days ?? 'custom'} onChange={(e) => (e.target.value === 'custom' ? set({ ...period }) : set({ days: e.target.value }))}>
            {presets.map((n) => (
              <option key={n} value={n}>
                {t('chart.lastDays', { count: n })}
              </option>
            ))}
            <option value="custom">{t('chart.custom')}</option>
          </Select>
        )}
      </Field>
      {days === null && (
        <>
          <Field label={t('common.from')}>{(p) => <Input {...p} type="date" value={period.from} max={period.to} onChange={(e) => e.target.value && set({ ...period, from: e.target.value })} />}</Field>
          <Field label={t('common.to')}>{(p) => <Input {...p} type="date" value={period.to} min={period.from} onChange={(e) => e.target.value && set({ ...period, to: e.target.value })} />}</Field>
        </>
      )}
    </div>
  );
}
