import { Suspense } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router';
import { api } from '@/api/client';
import { Loading, LoadError } from '@/components/ui/feedback';
import { Facts, Section } from '@/components/ui/layout';
import { optional } from '@/lib/optional';
import { usePageMeta } from '@/lib/page';
import { categoryName, useCategories } from './category';
import { ProviderList } from './provider-list';
import { SearchForm } from './search-form';

// Needs two answers from the server before it can be shown, so its code does not hold up the page.
const NextFreeNota = optional(() => import('./next-free').then((m) => m.NextFreeNota));

/** What happens after booking, in the order in which it happens. */
function Afterwards() {
  const { t } = useTranslation();
  return (
    <Section title={t('home.after.title')} className="max-w-3xl">
      <Facts className="-mt-4" items={(['pay', 'remind', 'change', 'cancelled'] as const).map((k) => [t(`home.after.${k}`), t(`home.after.${k}Body`)])} />
      <p>
        {t('home.owner')}{' '}
        <Link to="/for-business" viewTransition className="link">
          {t('home.businessAction')}
        </Link>
      </p>
    </Section>
  );
}

export function HomePage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  usePageMeta({ title: t('home.title'), description: t('home.description'), index: true, structuredData: { '@context': 'https://schema.org', '@type': 'WebSite', name: 'Temu.in', url: window.location.origin } });
  const categories = useCategories();
  const popular = api.useQuery('get', '/api/providers', { params: { query: { sort: 'rating', limit: 6 } } });
  const best = popular.data?.providers.find((p) => p.service_count > 0);
  const example = api.useQuery('get', '/api/providers/{providerId}', { params: { path: { providerId: best?.slug ?? '' } } }, { enabled: best !== undefined });
  return (
    <main className="sheet grid gap-20 pt-10 sm:pt-14 md:gap-24">
      <div>
        <h1 className="type-display">{t('home.heading')}</h1>
        <p className="mt-5 max-w-[46ch] text-lg text-soft sm:mt-7">{t('home.lead')}</p>
        <div className="mt-7 sm:mt-9">
          <SearchForm
            onSearch={({ q, city }) => {
              const params = new URLSearchParams();
              if (q) params.set('q', q);
              if (city) params.set('city', city);
              void navigate(`/search?${params}`, { viewTransition: true });
            }}
          />
        </div>
        <nav aria-label={t('home.categories')} className="mt-4 flex min-h-14 flex-wrap gap-x-5">
          {categories.length > 0 && (
            <>
              <span className="py-1.5 text-soft">{t('home.orPick')}</span>
              <ul className="contents">
                {categories.map((c) => (
                  <li key={c.slug}>
                    <Link to={`/search?category=${c.slug}`} viewTransition className="link inline-block py-1.5">
                      {categoryName(c)}
                    </Link>
                  </li>
                ))}
              </ul>
            </>
          )}
        </nav>
      </div>

      {(popular.isPending || popular.error || popular.data.providers.length > 0) && (
        <div className={best || popular.isPending ? 'grid items-start gap-x-16 gap-y-14 lg:grid-cols-[1fr_25rem]' : undefined}>
          <Section
            title={t('home.popular')}
            action={
              <Link to="/search" viewTransition className="link py-1">
                {t('home.all')}
              </Link>
            }
            className="gap-0"
          >
            {popular.isPending && <Loading rows={3} className="h-21" />}
            {popular.error && <LoadError error={popular.error} retry={() => void popular.refetch()} />}
            {popular.data && <ProviderList heading="h3" providers={popular.data.providers} className="border-t-0" />}
          </Section>
          {/* Keeps its place while the example is on its way. */}
          <div className="min-h-104">
            {example.data && (
              <Suspense>
                <NextFreeNota provider={example.data.provider} />
              </Suspense>
            )}
          </div>
        </div>
      )}

      <Afterwards />
    </main>
  );
}
