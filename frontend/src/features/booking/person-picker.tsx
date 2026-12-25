import { useTranslation } from 'react-i18next';
import type { Schemas } from '@/api/client';
import { choice, ChoiceRow } from '@/components/ui/form';

export function PersonPicker({ people, value, onChange }: { people: Schemas['StaffPerson'][]; value: string; onChange: (id: string) => void }) {
  const { t } = useTranslation();
  return (
    <fieldset className="mb-6">
      <legend className="type-label pb-2">{t('booking.stepPerson')}</legend>
      <ChoiceRow>
        {[{ id: '', name: t('booking.anyone') }, ...people].map((p) => (
          <label key={p.id} className={choice}>
            <input type="radio" name="person" className="sr-only" checked={value === p.id} onChange={() => onChange(p.id)} />
            {p.name}
          </label>
        ))}
      </ChoiceRow>
      {!value && <p className="mt-2 text-[0.9375rem] text-soft">{t('booking.anyoneHint')}</p>}
    </fieldset>
  );
}
