import { Store } from 'lucide-react';
import { useLayoutEffect, useRef, useState } from 'react';
import { Trans, useTranslation } from 'react-i18next';
import { Link, useNavigate, useNavigation } from 'react-router';
import { api } from '@/api/client';
import { Button } from '@/components/ui/button';
import { Loading, LoadError } from '@/components/ui/feedback';
import { cn } from '@/lib/cn';
import { usePageMeta } from '@/lib/page';
import { enter } from '@/motion/living-ui';
import { CategoryTiles } from './category-tiles';
import { isFirstVisit } from './first-visit';
import { FreeHour } from './free-hour';
import { SearchForm } from './search-form';
import { TopRated } from './top-rated';

/** What happens after booking, in the order in which it happens. The first is lit: it is what comes next. */
function Afterwards() {
  const { t } = useTranslation();
  return (
    <div>
      <section className="ls-night p-3 pb-13">
        <h2 className="type-heading px-4 pt-4 pb-4">{t('home.after.title')}</h2>
        <dl className="grid gap-1">
          {(['pay', 'remind', 'change', 'cancelled'] as const).map((k, i) => (
            <div key={k} className={cn('rounded-[16px] px-4 py-3', i === 0 && 'is-lit')}>
              <dt className="font-bold">{t(`home.after.${k}`)}</dt>
              <dd className="mt-0.5 text-soft">{t(`home.after.${k}Body`)}</dd>
            </div>
          ))}
        </dl>
      </section>
      {/* Lies over the edge of the panel, and out of it on a wide screen. */}
      <div className="ls-card -mt-9 mr-4 ml-4 flex items-center gap-4 p-4 lg:mr-8 lg:-ml-10">
        <span aria-hidden className="ls-icon shrink-0">
          <Store className="size-[46%]" strokeWidth={2.25} />
        </span>
        <p className="leading-snug">
          {t('home.owner')}{' '}
          <Link to="/for-business" viewTransition className="link">
            {t('home.businessAction')}
          </Link>
        </p>
      </div>
    </div>
  );
}

export function HomePage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  usePageMeta({ title: t('home.title'), description: t('home.description'), index: true, structuredData: { '@context': 'https://schema.org', '@type': 'WebSite', name: 'Temu.in', url: window.location.origin } });
  const popular = api.useQuery('get', '/api/providers', { params: { query: { sort: 'rating', limit: 6 } } });
  const best = popular.data?.providers.find((p) => p.service_count > 0);
  const example = api.useQuery('get', '/api/providers/{providerId}', { params: { path: { providerId: best?.slug ?? '' } } }, { enabled: best !== undefined });
  const [first] = useState(isFirstVisit);
  const page = useRef<HTMLElement>(null);
  // The two cards of the first screen land. The headline is there from the first frame.
  useLayoutEffect(() => {
    if (first && page.current) void enter([...page.current.querySelectorAll('[data-lands]')]);
  }, [first]);
  const searching = useNavigation().location?.pathname === '/search';
  return (
    <main ref={page} className="sheet pt-6 sm:pt-16 lg:pt-20">
      <div className="grid items-start gap-x-14 gap-y-17 lg:grid-cols-[1fr_28rem]">
        <div className="min-w-0">
          {/* The width keeps it on as many lines before the typeface arrives as after. */}
          <h1 className="type-display max-w-[8em] text-[clamp(2.25rem,0.9rem+7.4vw,4.75rem)] text-ink lg:text-[clamp(3.4rem,-1.55rem+8vw,4.8rem)]">
            <Trans i18nKey="home.heading" components={{ free: <em className="ls-ink front-word" /> }} />
          </h1>
          <p className="mt-4 max-w-[44ch] text-soft sm:mt-7 sm:text-lg">{t('home.lead')}</p>
          <div className="mt-5 sm:mt-9">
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
        </div>
        <FreeHour
          first={first}
          provider={example.data?.provider}
          none={popular.data && !best}
          failed={popular.isLoadingError || example.isLoadingError}
          busy={popular.isFetching || example.isFetching}
          retry={() => void (popular.isLoadingError ? popular.refetch() : example.refetch())}
        />
      </div>

      <div className="mt-12 lg:mt-16">
        <CategoryTiles />
      </div>

      {/* The sheets of the stack lie behind their card, but not behind the page. */}
      <div className="isolate mt-14 grid items-start gap-x-12 gap-y-14 lg:mt-20 lg:grid-cols-[1fr_24rem]">
        {popular.data?.providers.length !== 0 && (
          <section className="ls-card ls-stack p-2.5 lg:mt-16">
            <div className="flex items-center justify-between gap-2 px-3 pt-3 pb-4 sm:px-4">
              <h2 className="type-heading text-xl text-ink sm:text-2xl">{t('home.popular')}</h2>
              <Button asChild variant="pill" className="shrink-0 max-sm:px-4">
                <Link to="/search" viewTransition>
                  {t('home.all')}
                </Link>
              </Button>
            </div>
            <div className="ls-well p-1.5">
              {popular.isPending && <Loading rows={3} className="h-21" />}
              {popular.error && <LoadError error={popular.error} retry={() => void popular.refetch()} />}
              {popular.data && <TopRated providers={popular.data.providers} />}
            </div>
          </section>
        )}
        <Afterwards />
      </div>
    </main>
  );
}
