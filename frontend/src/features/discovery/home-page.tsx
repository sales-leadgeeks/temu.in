import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useNavigation } from 'react-router';
import { api } from '@/api/client';
import { Loading, LoadError } from '@/components/ui/feedback';
import { Facts, Section } from '@/components/ui/layout';
import { usePageMeta } from '@/lib/page';
import { categoryName, useCategories } from './category';
import { FreeHour } from './free-hour';
import { ProviderList } from './provider-list';
import { SearchForm } from './search-form';

/** What happens after booking, in the order in which it happens. */
function Afterwards() {
  const { t } = useTranslation();
  return (
    <Section title={t('home.after.title')}>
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
  const searching = useNavigation().location?.pathname === '/search';
  return (
    <main className="sheet grid gap-16 pt-8 sm:pt-12 lg:gap-24">
      <div className="grid items-start gap-x-16 gap-y-6 sm:gap-y-8 lg:grid-cols-[1fr_25rem]">
        <div className="min-w-0">
          {/* The width keeps it on as many lines before the typeface arrives as after. */}
          <h1 className="type-display max-w-[8em] text-[clamp(2.25rem,1.3rem+3.5vw,4.5rem)]">{t('home.heading')}</h1>
          <p className="mt-4 max-w-[46ch] text-lg text-soft sm:mt-6">{t('home.lead')}</p>
          <div className="mt-6 sm:mt-8">
            <SearchForm
              busy={searching}
              onSearch={({ q, city }) => {
                const params = new URLSearchParams();
                if (q) params.set('q', q);
                if (city) params.set('city', city);
                void navigate(`/search?${params}`, { viewTransition: true });
              }}
            />
          </div>
          {/* One line on a phone, to be pushed aside, so that the nota is on the first screen. */}
          <nav aria-label={t('home.categories')} className="mt-3 flex min-h-11 gap-x-4 max-sm:-mx-4 max-sm:overflow-x-auto max-sm:px-4 max-sm:whitespace-nowrap sm:mt-5 sm:min-h-18 sm:flex-wrap sm:gap-x-5">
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
        <FreeHour
          provider={example.data?.provider}
          none={popular.data && !best}
          failed={popular.isLoadingError || example.isLoadingError}
          busy={popular.isFetching || example.isFetching}
          retry={() => void (popular.isLoadingError ? popular.refetch() : example.refetch())}
        />
      </div>

      <div className="grid items-start gap-x-16 gap-y-16 lg:grid-cols-[1fr_25rem]">
        {popular.data?.providers.length !== 0 && (
          <Section
            title={t('home.popular')}
            action={
              <Link to="/search" viewTransition className="link -my-1 py-1">
                {t('home.all')}
              </Link>
            }
            className="gap-0"
          >
            {popular.isPending && <Loading rows={3} className="h-21" />}
            {popular.error && <LoadError error={popular.error} retry={() => void popular.refetch()} />}
            {popular.data && <ProviderList heading="h3" providers={popular.data.providers} className="border-t-0" />}
          </Section>
        )}
        <Afterwards />
      </div>
    </main>
  );
}
