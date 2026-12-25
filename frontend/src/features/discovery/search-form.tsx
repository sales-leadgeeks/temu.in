import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/form';
import { cn } from '@/lib/cn';
import { formText } from '@/lib/form-text';
import { press } from '@/motion/living-ui';
import { CitySelect } from './city-select';

const well = 'ls-well grid content-center px-4 py-1.5 sm:py-2.5 has-focus-visible:outline-3 has-focus-visible:outline-pen sm:px-5';
const field = 'min-h-8 sm:min-h-9 border-0 bg-transparent p-0 text-lg font-medium text-ink focus-visible:outline-none';

/** The front page is a form: what, and where. */
export function SearchForm({ onSearch, busy }: { onSearch: (values: { q: string; city: string }) => void; /** The results are on their way. */ busy?: boolean }) {
  const { t } = useTranslation();
  const [city, setCity] = useState('');
  return (
    <form
      role="search"
      data-lands
      className="ls-card grid grid-cols-[1fr_auto] gap-2.5 p-2.5 sm:grid-cols-[1.35fr_1fr_auto] lg:max-xl:grid-cols-[1fr_auto]"
      onSubmit={(event) => {
        event.preventDefault();
        const button = event.currentTarget.querySelector<HTMLButtonElement>('button[type=submit]');
        if (button) void press(button);
        onSearch({ q: formText(event.currentTarget, 'q'), city });
      }}
    >
      <label className={cn(well, 'max-sm:col-span-2 lg:max-xl:col-span-2')}>
        <span className="type-small text-soft">{t('discovery.what')}</span>
        <Input name="q" type="search" maxLength={100} placeholder={t('discovery.whatPlaceholder')} className={field} />
      </label>
      <label className={well}>
        <span className="type-small text-soft">{t('discovery.where')}</span>
        <CitySelect onlyUsed placeholder={t('discovery.anyCity')} value={city} onChange={(e) => setCity(e.target.value)} className={cn(field, '-ml-1 pr-5')} />
      </label>
      <Button type="submit" variant="gloss" size="lg" busy={busy} className="mx-1.5 min-h-14 self-center px-5.5 text-lg sm:px-7">
        {t('discovery.search')}
      </Button>
    </form>
  );
}
