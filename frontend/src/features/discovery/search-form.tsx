import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/form';
import { formText } from '@/lib/form-text';
import { cn } from '@/lib/cn';
import { CitySelect } from './city-select';

/** The first two lines of the form: what, and where. */
export function SearchForm({ q, city, large, instant, onSearch }: { q?: string; city?: string; large?: boolean; /** Choosing a city searches at once. */ instant?: boolean; onSearch: (values: { q: string; city: string }) => void }) {
  const { t } = useTranslation();
  const [place, setPlace] = useState(city ?? '');
  const cell = 'grid content-center px-4 py-2.5 focus-within:bg-field sm:px-5';
  const field = cn('min-h-9 border-0 bg-transparent p-0 focus-visible:outline-none', large ? 'text-xl sm:text-2xl' : 'text-lg');
  return (
    <form
      role="search"
      className="grid border-[1.5px] border-print bg-raised sm:grid-cols-[1.35fr_1fr_auto]"
      onSubmit={(event) => {
        event.preventDefault();
        onSearch({ q: formText(event.currentTarget, 'q'), city: place });
      }}
    >
      <label className={cn(cell, 'has-focus-visible:outline-3 has-focus-visible:-outline-offset-3 has-focus-visible:outline-pen')}>
        <span className="type-label">{t('discovery.what')}</span>
        <Input name="q" type="search" maxLength={100} defaultValue={q} placeholder={t('discovery.whatPlaceholder')} className={field} />
      </label>
      <label className={cn(cell, 'border-t has-focus-visible:outline-3 has-focus-visible:-outline-offset-3 has-focus-visible:outline-pen sm:border-t-0 sm:border-l')}>
        <span className="type-label">{t('discovery.where')}</span>
        <CitySelect
          onlyUsed
          placeholder={t('discovery.anyCity')}
          value={place}
          onChange={(e) => {
            setPlace(e.target.value);
            if (instant) onSearch({ q: formText(e.currentTarget.form!, 'q'), city: e.target.value });
          }}
          className={cn(field, '-ml-1 pr-6')}
        />
      </label>
      <Button type="submit" size="lg" className={cn('rounded-none max-sm:min-h-14', large ? 'sm:min-h-21 sm:px-10 sm:text-lg' : 'sm:px-8')}>
        {t('discovery.search')}
      </Button>
    </form>
  );
}
