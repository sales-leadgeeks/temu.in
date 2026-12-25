import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/form';
import { cn } from '@/lib/cn';
import { formText } from '@/lib/form-text';
import { CitySelect } from './city-select';

const cell = 'grid content-center px-4 py-2.5 focus-within:bg-field has-focus-visible:outline-3 has-focus-visible:-outline-offset-3 has-focus-visible:outline-pen sm:px-5';
const field = 'min-h-9 border-0 bg-transparent p-0 text-xl focus-visible:outline-none sm:text-2xl';

/** The front page is a form: what, and where. */
export function SearchForm({ onSearch }: { onSearch: (values: { q: string; city: string }) => void }) {
  const { t } = useTranslation();
  const [city, setCity] = useState('');
  return (
    <form
      role="search"
      className="grid border-[1.5px] border-print bg-raised sm:grid-cols-[1.35fr_1fr_auto]"
      onSubmit={(event) => {
        event.preventDefault();
        onSearch({ q: formText(event.currentTarget, 'q'), city });
      }}
    >
      <label className={cell}>
        <span className="type-label">{t('discovery.what')}</span>
        <Input name="q" type="search" maxLength={100} placeholder={t('discovery.whatPlaceholder')} className={field} />
      </label>
      <label className={cn(cell, 'border-t sm:border-t-0 sm:border-l')}>
        <span className="type-label">{t('discovery.where')}</span>
        <CitySelect onlyUsed placeholder={t('discovery.anyCity')} value={city} onChange={(e) => setCity(e.target.value)} className={cn(field, '-ml-1 pr-6')} />
      </label>
      <Button type="submit" size="lg" className="rounded-none max-sm:min-h-14 sm:min-h-21 sm:px-10 sm:text-lg">
        {t('discovery.search')}
      </Button>
    </form>
  );
}
