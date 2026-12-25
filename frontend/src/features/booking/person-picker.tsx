import { useTranslation } from 'react-i18next';
import type { Schemas } from '@/api/client';

export function PersonPicker({ people, value, onChange }: { people: Schemas['StaffPerson'][]; value: string; onChange: (id: string) => void }) {
  const { t } = useTranslation();
  return (
    <fieldset className="mb-6">
      <legend className="mb-2 font-bold">{t('booking.stepPerson')}</legend>
      <div className="flex flex-wrap gap-2">
        {[{ id: '', name: t('booking.anyone') }, ...people].map((p) => (
          <label
            key={p.id}
            className="grid min-h-11 cursor-pointer content-center rounded-lg border border-line-strong bg-surface px-4 py-1.5 font-semibold hover:border-brand has-checked:border-brand has-checked:bg-brand has-checked:text-on-brand has-focus-visible:outline-3 has-focus-visible:outline-offset-2 has-focus-visible:outline-brand"
          >
            <input type="radio" name="person" className="sr-only" checked={value === p.id} onChange={() => onChange(p.id)} />
            {p.name}
          </label>
        ))}
      </div>
      {!value && <p className="mt-2 text-sm text-ink-soft">{t('booking.anyoneHint')}</p>}
    </fieldset>
  );
}
