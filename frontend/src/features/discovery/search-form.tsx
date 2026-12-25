import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/form';
import { cn } from '@/lib/cn';
import { formText } from '@/lib/form-text';
import { press } from '@/motion/living-ui';
import { CitySelect } from './city-select';

const cell = 'grid content-center rounded-2xl px-4 py-2 focus-within:bg-field has-focus-visible:outline-3 has-focus-visible:-outline-offset-3 has-focus-visible:outline-pen';
const field = 'min-h-9 border-0 bg-transparent p-0 text-xl focus-visible:outline-none';

/** The front page is a form: what, and where. */
export function SearchForm({ onSearch, busy }: { onSearch: (values: { q: string; city: string }) => void; /** The results are on their way. */ busy?: boolean }) {
  const { t } = useTranslation();
  const [city, setCity] = useState('');
  return (
    <form
      role="search"
      className="living-card grid grid-cols-[1fr_auto] items-stretch gap-1.5 p-2 sm:grid-cols-[1.35fr_1fr_auto]"
      onSubmit={(event) => {
        event.preventDefault();
        const button = event.currentTarget.querySelector('button[type=submit]');
        if (button) void press(button);
        onSearch({ q: formText(event.currentTarget, 'q'), city });
      }}
    >
      <label className={cn(cell, 'max-sm:col-span-2')}>
        <span className="type-label">{t('discovery.what')}</span>
        <Input name="q" type="search" maxLength={100} placeholder={t('discovery.whatPlaceholder')} className={field} />
      </label>
      <label className={cell}>
        <span className="type-label">{t('discovery.where')}</span>
        <CitySelect onlyUsed placeholder={t('discovery.anyCity')} value={city} onChange={(e) => setCity(e.target.value)} className={cn(field, '-ml-1 pr-6')} />
      </label>
      <Button type="submit" size="lg" busy={busy} className="relative rounded-2xl px-8 text-lg">
        {t('discovery.search')}
      </Button>
    </form>
  );
}
