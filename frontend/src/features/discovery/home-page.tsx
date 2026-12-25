import { Search } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router';
import { api } from '@/api/client';
import { Button } from '@/components/ui/button';
import { Loading, LoadError } from '@/components/ui/feedback';
import { Field, Input } from '@/components/ui/form';
import { cn } from '@/lib/cn';
import { formatDate, isoDate, parseDate, today } from '@/lib/format';
import { usePageMeta } from '@/lib/page';
import { categoryName, useCategories } from './category';
import { CitySelect } from './city-select';
import { ProviderGrid } from './provider-card';

/** This month as a printed wall calendar: Sundays red, today circled in pen. */
function WallCalendar() {
  const now = today();
  const first = parseDate(`${now.slice(0, 8)}01`);
  const days = new Date(Date.UTC(first.getUTCFullYear(), first.getUTCMonth() + 1, 0)).getUTCDate();
  const cells: (string | null)[] = [
    ...Array.from({ length: first.getUTCDay() }, () => null),
    ...Array.from({ length: days }, (_, i) => isoDate(new Date(Date.UTC(first.getUTCFullYear(), first.getUTCMonth(), i + 1))))
  ];
  return (
    <div aria-hidden className="relative rotate-1 rounded-md bg-white text-[#14222b] shadow-[0_24px_48px_-20px_rgb(20_34_43/0.55)] max-md:hidden">
      <div className="flex items-end justify-between rounded-t-md bg-[#0b6b62] px-5 pt-6 pb-3 text-white">
        <span className="text-xl font-extrabold capitalize">{formatDate(now, 'monthYear')}</span>
        <span className="absolute top-2 left-1/2 h-2 w-16 -translate-x-1/2 rounded-full bg-[#084a43]" />
      </div>
      <div className="grid grid-cols-7 gap-y-1 p-4 text-center">
        {Array.from({ length: 7 }, (_, i) => (
          <span key={i} className={cn('pb-1 text-xs font-bold', i === 0 && 'text-[#bd2d19]')}>
            {formatDate(`2023-01-0${i + 1}`, 'weekday').slice(0, 3)}
          </span>
        ))}
        {cells.map((date, i) => (
          <span key={i} className={cn('relative grid h-12 place-items-center font-numeral text-2xl', i % 7 === 0 && 'text-[#bd2d19]')}>
            {date && Number(date.slice(8))}
            {date === now && (
              <svg viewBox="0 0 48 48" className="absolute inset-0 m-auto size-12 -rotate-12 overflow-visible" fill="none" stroke="#f0b400" strokeWidth="3.5" strokeLinecap="round">
                <path d="M30 5C15 1 4 11 5 25c1 13 12 20 24 17s18-15 14-26C40 7 31 3 20 6" />
              </svg>
            )}
          </span>
        ))}
      </div>
    </div>
  );
}

function SearchForm() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [q, setQ] = useState('');
  const [city, setCity] = useState('');
  return (
    <form
      role="search"
      className="grid gap-3 rounded-2xl border bg-surface p-4 shadow-sheet sm:grid-cols-[1.3fr_1fr_auto] sm:items-end"
      onSubmit={(event) => {
        event.preventDefault();
        const params = new URLSearchParams();
        if (q.trim()) params.set('q', q.trim());
        if (city) params.set('city', city);
        void navigate(`/search?${params}`);
      }}
    >
      <Field label={t('discovery.what')}>{(p) => <Input {...p} type="search" maxLength={100} placeholder={t('discovery.whatPlaceholder')} value={q} onChange={(e) => setQ(e.target.value)} />}</Field>
      <Field label={t('discovery.where')}>{(p) => <CitySelect {...p} onlyUsed placeholder={t('discovery.anyCity')} value={city} onChange={(e) => setCity(e.target.value)} />}</Field>
      <Button type="submit">
        <Search aria-hidden />
        {t('discovery.search')}
      </Button>
    </form>
  );
}

export function HomePage() {
  const { t } = useTranslation();
  usePageMeta({ title: t('home.title'), description: t('home.description'), index: true, structuredData: { '@context': 'https://schema.org', '@type': 'WebSite', name: 'Temu.in', url: window.location.origin } });
  const categories = useCategories();
  const popular = api.useQuery('get', '/api/providers', { params: { query: { sort: 'rating', limit: 6 } } });
  const steps = [
    [t('home.step1Title'), t('home.step1')],
    [t('home.step2Title'), t('home.step2')],
    [t('home.step3Title'), t('home.step3')]
  ];
  return (
    <main>
      <section className="border-b bg-brand-soft">
        <div className="mx-auto grid max-w-6xl items-center gap-10 px-4 py-10 sm:py-14 md:grid-cols-[1.25fr_1fr] md:gap-14">
          <div className="grid gap-6">
            <h1 className="text-4xl leading-[1.08] font-extrabold tracking-tight sm:text-5xl">{t('home.heading')}</h1>
            <p className="max-w-xl text-lg text-ink-soft">{t('home.lead')}</p>
            <SearchForm />
          </div>
          <WallCalendar />
        </div>
      </section>

      <div className="mx-auto grid max-w-6xl gap-14 px-4 py-12">
        <section aria-labelledby="categories">
          <h2 id="categories" className="mb-4 text-2xl font-extrabold tracking-tight">
            {t('home.categories')}
          </h2>
          <ul className="flex flex-wrap gap-2">
            {categories.map((c) => (
              <li key={c.slug}>
                <Link to={`/search?category=${c.slug}`} className="inline-flex min-h-11 items-center rounded-lg border border-line-strong bg-surface px-4 font-semibold hover:border-brand hover:text-brand">
                  {categoryName(c)}
                </Link>
              </li>
            ))}
          </ul>
        </section>

        {(popular.isPending || popular.error || popular.data.providers.length > 0) && (
          <section aria-labelledby="popular">
            <div className="mb-4 flex flex-wrap items-baseline justify-between gap-2">
              <h2 id="popular" className="text-2xl font-extrabold tracking-tight">
                {t('home.popular')}
              </h2>
              <Link to="/search" className="font-semibold text-brand hover:underline">
                {t('home.all')}
              </Link>
            </div>
            {popular.isPending && <Loading className="h-32" />}
            {popular.error && <LoadError error={popular.error} retry={() => void popular.refetch()} />}
            {popular.data && <ProviderGrid heading="h3" providers={popular.data.providers} />}
          </section>
        )}

        <section aria-labelledby="how">
          <h2 id="how" className="mb-4 text-2xl font-extrabold tracking-tight">
            {t('home.how')}
          </h2>
          <ol className="grid gap-4 md:grid-cols-3">
            {steps.map(([title, text], i) => (
              <li key={i} className="grid grid-cols-[auto_1fr] gap-4 rounded-2xl border bg-surface p-5">
                <span aria-hidden className="font-numeral text-5xl leading-none text-brand">
                  {i + 1}
                </span>
                <div>
                  <h3 className="font-bold">{title}</h3>
                  <p className="text-ink-soft">{text}</p>
                </div>
              </li>
            ))}
          </ol>
        </section>

        <section className="grid items-center gap-5 rounded-2xl bg-ink p-6 text-ground sm:grid-cols-[1fr_auto] sm:p-8">
          <div>
            <h2 className="text-2xl font-extrabold tracking-tight">{t('home.businessTitle')}</h2>
            <p className="mt-1 max-w-xl opacity-85">{t('home.businessBody')}</p>
          </div>
          <Button asChild size="lg" className="bg-ground text-ink hover:bg-brand-soft">
            <Link to="/for-business">{t('home.businessAction')}</Link>
          </Button>
        </section>
      </div>
    </main>
  );
}
