import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router';
import { api } from '@/api/client';
import type { Copy } from '@/components/nota';
import { Loading, LoadError } from '@/components/ui/feedback';
import { Section } from '@/components/ui/layout';
import { cn } from '@/lib/cn';
import { usePageMeta } from '@/lib/page';
import { categoryName, useCategories } from './category';
import { NextFreeNota } from './next-free';
import { ProviderList } from './provider-list';
import { SearchForm } from './search-form';

/** One of the three copies, with what it is good for. */
function Sheet({ copy, title, children, className }: { copy: Copy; title: string; children: ReactNode; className?: string }) {
  return (
    <li data-copy={copy} className={cn('border-[1.5px] border-print bg-ground px-5 pt-4 pb-7 text-ink sm:px-6', className)}>
      <h3 className="mb-3 border-b-3 border-double border-print pb-2.5 text-xl font-[760] tracking-tight font-stretch-[108%] text-print">{title}</h3>
      {children}
    </li>
  );
}

/** What happens after booking, told by the three people who get a copy. */
function Copies() {
  const { t } = useTranslation();
  const facts = (keys: ('yours1' | 'yours2' | 'yours3' | 'theirs1' | 'theirs2' | 'ours1' | 'ours2')[]) => (
    <ul className="grid gap-2.5">
      {keys.map((k) => (
        <li key={k}>{t(`home.copies.${k}`)}</li>
      ))}
    </ul>
  );
  return (
    <section aria-labelledby="copies">
      <h2 id="copies" className="type-title max-w-[16ch]">
        {t('home.copies.title')}
      </h2>
      {/* The sheets lie on top of each other as they do in the pad: white first. */}
      <ol className="mt-8 grid lg:grid-cols-[1.35fr_1fr_1fr]">
        <Sheet copy="white" title={t('home.copies.yours')} className="relative z-2 lg:pb-14">
          {facts(['yours1', 'yours2', 'yours3'])}
        </Sheet>
        <Sheet copy="pink" title={t('home.copies.theirs')} className="relative z-1 -mt-px lg:mt-5 lg:-ml-px lg:pb-9">
          {facts(['theirs1', 'theirs2'])}
          <Link to="/for-business" viewTransition className="link mt-4 inline-block py-1">
            {t('home.businessAction')}
          </Link>
        </Sheet>
        <Sheet copy="yellow" title={t('home.copies.ours')} className="-mt-px lg:mt-10 lg:-ml-px lg:pb-4">
          {facts(['ours1', 'ours2'])}
          <Link to="/refunds" viewTransition className="link mt-4 inline-block py-1">
            {t('legal.refunds')}
          </Link>
        </Sheet>
      </ol>
    </section>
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
            large
            onSearch={({ q, city }) => {
              const params = new URLSearchParams();
              if (q) params.set('q', q);
              if (city) params.set('city', city);
              void navigate(`/search?${params}`, { viewTransition: true });
            }}
          />
        </div>
        <nav aria-label={t('home.categories')} className="mt-4 min-h-14 leading-loose">
          {categories.length > 0 && (
            <>
              <span className="text-soft">{t('home.orPick')} </span>
              {categories.map((c, i) => (
                <span key={c.slug}>
                  <Link to={`/search?category=${c.slug}`} viewTransition className="link inline-block py-0.5">
                    {categoryName(c)}
                  </Link>
                  {i < categories.length - 1 && ', '}
                </span>
              ))}
            </>
          )}
        </nav>
      </div>

      {(popular.isPending || popular.error || popular.data.providers.length > 0) && (
        <div className="grid items-start gap-x-16 gap-y-14 lg:grid-cols-[1fr_25rem]">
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
          <div className="min-h-104">{example.data && <NextFreeNota provider={example.data.provider} />}</div>
        </div>
      )}

      <Copies />
    </main>
  );
}
