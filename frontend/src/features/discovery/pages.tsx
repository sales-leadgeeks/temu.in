import { Clock, MapPin, Phone, SlidersHorizontal } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useParams, useSearchParams } from 'react-router';
import { api, type Schemas } from '@/api/client';
import { ApiError } from '@/api/errors';
import { NotFoundPage } from '@/app/status-pages';
import { Rating } from '@/components/rating';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import { EmptyState, Loading, LoadError, PageLoading } from '@/components/ui/feedback';
import { Field, Input, Select } from '@/components/ui/form';
import { Card, Facts, PageHeader, Pagination } from '@/components/ui/layout';
import { ReviewList } from '@/features/review/review-list';
import { cn } from '@/lib/cn';
import { formText } from '@/lib/forms';
import { count, formatDate, rupiah, today } from '@/lib/format';
import { useDuration } from '@/lib/duration';
import { usePageMeta } from '@/lib/page';
import { categoryName, useCategories } from './category';
import { CitySelect } from './city-select';
import { FavoriteButton } from './favorite-button';
import { ProviderGrid, ProviderPhoto } from './provider-card';

const sorts = ['relevance', 'rating', 'price', 'newest'] as const;

function numberParam(params: URLSearchParams, name: string) {
  const value = Number(params.get(name));
  return params.get(name) && Number.isFinite(value) && value >= 0 ? value : undefined;
}

export function SearchPage() {
  const { t } = useTranslation();
  const [params, setParams] = useSearchParams();
  const [open, setOpen] = useState(false);
  const categories = useCategories();
  const sort = sorts.find((s) => s === params.get('sort')) ?? 'relevance';
  const query = {
    q: params.get('q') ?? undefined,
    category: params.get('category') ?? undefined,
    city: params.get('city') ?? undefined,
    min_price: numberParam(params, 'min_price'),
    max_price: numberParam(params, 'max_price'),
    min_rating: numberParam(params, 'min_rating'),
    sort,
    page: numberParam(params, 'page') ?? 1,
    limit: 12
  };
  const result = api.useQuery('get', '/api/providers', { params: { query } }, { placeholderData: (previous) => previous });

  // Every filter lives in the address, so results can be shared and the back button works.
  const set = (changes: Record<string, string>) =>
    setParams((previous) => {
      const next = new URLSearchParams(previous);
      if (!('page' in changes)) next.delete('page');
      for (const [key, value] of Object.entries(changes)) {
        if (value) next.set(key, value);
        else next.delete(key);
      }
      return next;
    });
  const active = ['category', 'city', 'min_price', 'max_price', 'min_rating'].filter((k) => params.get(k)).length;
  const category = categories.find((c) => c.slug === query.category);
  const title = [category ? categoryName(category) : t('discovery.allProviders'), query.city && t('discovery.inCity', { city: query.city })].filter(Boolean).join(' ');
  usePageMeta({ title, description: t('discovery.searchDescription', { what: title }), index: !params.get('q') });

  const filters = (
    <div className="grid gap-4">
      <Field label={t('discovery.category')}>
        {(p) => (
          <Select {...p} value={query.category ?? ''} onChange={(e) => set({ category: e.target.value })}>
            <option value="">{t('discovery.anyCategory')}</option>
            {categories.map((c) => (
              <option key={c.slug} value={c.slug}>
                {categoryName(c)}
              </option>
            ))}
          </Select>
        )}
      </Field>
      <Field label={t('discovery.where')}>{(p) => <CitySelect {...p} onlyUsed placeholder={t('discovery.anyCity')} value={query.city ?? ''} onChange={(e) => set({ city: e.target.value })} />}</Field>
      <fieldset className="grid gap-1.5">
        <legend className="mb-1.5 text-sm font-semibold">{t('discovery.price')}</legend>
        <div className="grid grid-cols-2 gap-2">
          {(['min_price', 'max_price'] as const).map((name) => (
            <Input
              key={`${name}-${query[name] ?? ''}`}
              type="number"
              inputMode="numeric"
              min={0}
              step={10000}
              aria-label={name === 'min_price' ? t('discovery.minPrice') : t('discovery.maxPrice')}
              placeholder={name === 'min_price' ? t('discovery.min') : t('discovery.max')}
              defaultValue={query[name] ?? ''}
              onBlur={(e) => e.target.value !== String(query[name] ?? '') && set({ [name]: e.target.value })}
              onKeyDown={(e) => e.key === 'Enter' && e.currentTarget.blur()}
            />
          ))}
        </div>
      </fieldset>
      <Field label={t('discovery.minRating')}>
        {(p) => (
          <Select {...p} value={query.min_rating ?? ''} onChange={(e) => set({ min_rating: e.target.value })}>
            <option value="">{t('discovery.anyRating')}</option>
            {[3, 4, 4.5].map((n) => (
              <option key={n} value={n}>
                {t('discovery.ratingFrom', { rating: count(n) })}
              </option>
            ))}
          </Select>
        )}
      </Field>
      {active > 0 && (
        <Button variant="quiet" onClick={() => set({ category: '', city: '', min_price: '', max_price: '', min_rating: '' })}>
          {t('discovery.clear')}
        </Button>
      )}
    </div>
  );

  return (
    <main className="mx-auto max-w-6xl px-4 py-8">
      <PageHeader title={title}>{result.data && t('discovery.found', { count: result.data.pagination.total })}</PageHeader>
      <form
        role="search"
        className="mb-6 grid grid-cols-[1fr_auto] gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          set({ q: formText(e.currentTarget, 'q') });
        }}
      >
        <Input key={query.q} name="q" type="search" maxLength={100} defaultValue={query.q} aria-label={t('discovery.what')} placeholder={t('discovery.whatPlaceholder')} />
        <Button type="submit">{t('discovery.search')}</Button>
      </form>
      <div className="grid items-start gap-8 lg:grid-cols-[15rem_1fr]">
        <aside aria-label={t('discovery.filters')} className="sticky top-24 max-lg:hidden">
          {filters}
        </aside>
        <div>
          <div className="mb-4 flex items-end justify-between gap-3">
            <Button variant="secondary" className="lg:hidden" onClick={() => setOpen(true)}>
              <SlidersHorizontal aria-hidden />
              {active ? t('discovery.filtersActive', { count: active }) : t('discovery.filters')}
            </Button>
            <Select className="ml-auto w-auto" aria-label={t('discovery.sort')} value={sort} onChange={(e) => set({ sort: e.target.value })}>
              {sorts.map((s) => (
                <option key={s} value={s}>
                  {t(`discovery.sorts.${s}`)}
                </option>
              ))}
            </Select>
          </div>
          {result.isPending && <Loading className="h-36" />}
          {result.error && <LoadError error={result.error} retry={() => void result.refetch()} />}
          {result.data &&
            (result.data.providers.length > 0 ? (
              <div className={cn('transition-opacity', result.isPlaceholderData && 'opacity-60')}>
                <ProviderGrid providers={result.data.providers} eager={3} />
                <Pagination meta={result.data.pagination} onPage={(page) => set({ page: String(page) })} />
              </div>
            ) : (
              <EmptyState
                title={t('discovery.nothing')}
                action={
                  <Button asChild variant="secondary">
                    <Link to="/search">{t('discovery.showAll')}</Link>
                  </Button>
                }
              >
                {t('discovery.nothingHint')}
              </EmptyState>
            ))}
        </div>
      </div>
      <Dialog open={open} onClose={() => setOpen(false)} title={t('discovery.filters')} footer={<Button onClick={() => setOpen(false)}>{t('discovery.showResults', { count: result.data?.pagination.total ?? 0 })}</Button>}>
        {filters}
      </Dialog>
    </main>
  );
}

function Gallery({ provider }: { provider: Schemas['ProviderPage'] }) {
  const { t } = useTranslation();
  const [shown, setShown] = useState(0);
  const photo = provider.photos[shown] as Schemas['Photo'] | undefined;
  return (
    <div className="grid gap-2">
      <ProviderPhoto photo={photo} name={provider.business_name} size="large" eager className={cn('w-full rounded-2xl', photo ? 'aspect-[16/10]' : 'aspect-[16/6]')} />
      {provider.photos.length > 1 && (
        <ul className="flex gap-2 relative overflow-x-auto p-1">
          {provider.photos.map((p, i) => (
            <li key={p.id} className="shrink-0">
              <button
                type="button"
                aria-label={t('discovery.photo', { n: i + 1, total: provider.photos.length })}
                aria-pressed={i === shown}
                onClick={() => setShown(i)}
                className="block rounded-lg aria-pressed:outline-3 aria-pressed:outline-brand"
              >
                <img src={p.small_url} alt="" width={80} height={60} loading="lazy" className="h-15 w-20 rounded-lg object-cover" />
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

function OpeningHours({ provider }: { provider: Schemas['ProviderPage'] }) {
  const { t } = useTranslation();
  const now = new Date(`${today(provider.timezone)}T00:00:00Z`).getUTCDay();
  return (
    <table className="w-full text-[0.95rem]">
      <caption className="sr-only">{t('discovery.hours')}</caption>
      <tbody>
        {[1, 2, 3, 4, 5, 6, 0].map((day) => {
          const windows = provider.opening_hours.filter((h) => h.day_of_week === day);
          return (
            <tr key={day} className={cn('align-top', day === now && 'font-bold')}>
              <th scope="row" className={cn('py-1 pr-4 text-left', day === now ? 'font-bold' : 'font-normal', day === 0 && 'text-holiday')}>
                {formatDate(`2023-01-0${day + 1}`, 'weekday')}
              </th>
              <td className="py-1 text-right tabular-nums">{windows.length ? windows.map((w) => <div key={w.start_time}>{`${w.start_time}–${w.end_time}`}</div>) : t('discovery.closed')}</td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}

export function ProviderPage() {
  const { slug = '' } = useParams();
  const { data, error, isPending, refetch } = api.useQuery('get', '/api/providers/{providerId}', { params: { path: { providerId: slug } } });
  if (isPending) return <PageLoading />;
  if ((error as unknown) instanceof ApiError && (error as unknown as ApiError).status === 404) return <NotFoundPage />;
  if (error) {
    return (
      <main className="mx-auto max-w-3xl px-4 py-10">
        <LoadError error={error} retry={() => void refetch()} />
      </main>
    );
  }
  return <Provider provider={data.provider} />;
}

function Provider({ provider }: { provider: Schemas['ProviderPage'] }) {
  const { t } = useTranslation();
  const duration = useDuration();
  usePageMeta({
    title: [provider.business_name, provider.city].filter(Boolean).join(', '),
    description: provider.description || t('discovery.providerDescription', { name: [provider.business_name, provider.city].filter(Boolean).join(', ') }),
    image: provider.photos[0]?.medium_url,
    index: true,
    structuredData: {
      '@context': 'https://schema.org',
      '@type': 'LocalBusiness',
      name: provider.business_name,
      description: provider.description || undefined,
      url: `${window.location.origin}/p/${provider.slug}`,
      telephone: provider.phone || undefined,
      image: provider.photos.map((p) => window.location.origin + p.medium_url),
      address: { '@type': 'PostalAddress', streetAddress: provider.address, addressLocality: provider.city || undefined, addressCountry: 'ID' },
      aggregateRating: provider.rating_count ? { '@type': 'AggregateRating', ratingValue: provider.rating_avg, reviewCount: provider.rating_count } : undefined
    }
  });
  const { rules } = provider;
  const bookable = provider.services.length > 0;
  return (
    <main className="mx-auto max-w-6xl px-4 py-6 sm:py-8">
      <div className="grid items-start gap-8 lg:grid-cols-[1.6fr_1fr]">
        <div className="grid gap-8">
          <Gallery provider={provider} />
          <header className="grid gap-2">
            <p className="text-ink-soft">
              <Link to={`/search?category=${provider.category.slug}`} className="hover:text-brand hover:underline">
                {categoryName(provider.category)}
              </Link>
            </p>
            <h1 className="text-3xl font-extrabold tracking-tight sm:text-4xl">{provider.business_name}</h1>
            <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
              <Rating average={provider.rating_avg} total={provider.rating_count} />
              {provider.city && (
                <span className="flex items-center gap-1 text-sm text-ink-soft">
                  <MapPin className="size-4" aria-hidden />
                  {provider.city}
                </span>
              )}
            </div>
            {provider.description && <p className="max-w-prose whitespace-pre-line">{provider.description}</p>}
          </header>

          <section aria-labelledby="services">
            <h2 id="services" className="mb-3 text-2xl font-extrabold tracking-tight">
              {t('discovery.services')}
            </h2>
            {bookable ? (
              <ul className="grid gap-3">
                {provider.services.map((s) => (
                  <li key={s.id} className="grid gap-3 rounded-2xl border bg-surface p-4 sm:grid-cols-[1fr_auto] sm:items-center">
                    <div>
                      <h3 className="font-bold">{s.name}</h3>
                      {s.description && <p className="text-[0.95rem] text-ink-soft">{s.description}</p>}
                      <p className="mt-1 flex flex-wrap items-center gap-x-4 text-[0.95rem]">
                        <strong>{s.price ? rupiah(s.price) : t('common.free')}</strong>
                        <span className="inline-flex items-center gap-1 text-ink-soft">
                          <Clock className="size-4" aria-hidden />
                          {duration(s.duration)}
                        </span>
                      </p>
                    </div>
                    <Button asChild variant="secondary">
                      <Link to={`/p/${provider.slug}/book?service=${s.id}`} aria-label={t('discovery.chooseTimeFor', { service: s.name })}>
                        {t('discovery.chooseTime')}
                      </Link>
                    </Button>
                  </li>
                ))}
              </ul>
            ) : (
              <EmptyState title={t('discovery.noServices')} />
            )}
          </section>

          <section aria-labelledby="reviews">
            <h2 id="reviews" className="mb-3 text-2xl font-extrabold tracking-tight">
              {t('review.title')}
            </h2>
            <ReviewList providerId={provider.id} />
          </section>
        </div>

        <aside className="grid gap-4 lg:sticky lg:top-24">
          <div className="flex flex-wrap gap-2">
            {bookable && (
              <Button asChild size="lg" className="flex-1">
                <Link to={`/p/${provider.slug}/book`}>{t('discovery.book')}</Link>
              </Button>
            )}
            <FavoriteButton providerId={provider.id} />
          </div>
          <Card className="grid gap-4">
            <h2 className="text-lg font-bold">{t('discovery.contact')}</h2>
            <p className="flex gap-2">
              <MapPin className="mt-0.5 size-5 shrink-0 text-ink-soft" aria-hidden />
              <span>
                {[provider.address, provider.city].filter(Boolean).join(', ')}
                <a
                  href={`https://www.google.com/maps/search/?api=1&query=${encodeURIComponent(`${provider.business_name}, ${provider.address}, ${provider.city}`)}`}
                  target="_blank"
                  rel="noreferrer"
                  className="block font-semibold text-brand hover:underline"
                >
                  {t('discovery.openMap')}
                </a>
              </span>
            </p>
            {provider.phone && (
              <p className="flex gap-2">
                <Phone className="mt-0.5 size-5 shrink-0 text-ink-soft" aria-hidden />
                <a href={`tel:${provider.phone.replace(/[^+\d]/g, '')}`} className="font-semibold text-brand hover:underline">
                  {provider.phone}
                </a>
              </p>
            )}
          </Card>
          <Card>
            <h2 className="mb-2 text-lg font-bold">
              {t('discovery.hours')} <span className="text-sm font-normal text-ink-soft">({provider.timezone_label})</span>
            </h2>
            <OpeningHours provider={provider} />
          </Card>
          {provider.staff.length > 1 && (
            <Card>
              <h2 className="mb-2 text-lg font-bold">{t('team.meet')}</h2>
              <ul className="grid gap-1">
                {provider.staff.map((p) => (
                  <li key={p.id}>
                    <strong>{p.name}</strong>
                    <span className="block text-sm text-ink-soft">
                      {provider.services
                        .filter((s) => p.service_ids.includes(s.id))
                        .map((s) => s.name)
                        .join(', ')}
                    </span>
                  </li>
                ))}
              </ul>
            </Card>
          )}
          <Card>
            <h2 className="mb-3 text-lg font-bold">{t('discovery.policies')}</h2>
            <Facts
              className="sm:grid-cols-1 sm:gap-y-1 [&_dd]:mb-2"
              items={[
                [t('discovery.notice'), rules.min_notice_minutes ? t('discovery.noticeValue', { duration: duration(rules.min_notice_minutes) }) : t('discovery.noNotice')],
                [t('discovery.advance'), t('discovery.advanceValue', { count: rules.max_advance_days })],
                [t('discovery.cancellation'), rules.cancellation_cutoff_hours ? t('discovery.cancellationValue', { duration: duration(rules.cancellation_cutoff_hours * 60) }) : t('discovery.cancellationAlways')]
              ]}
            />
          </Card>
        </aside>
      </div>
    </main>
  );
}
