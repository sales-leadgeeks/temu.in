import { SlidersHorizontal } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useSearchParams } from 'react-router';
import { api } from '@/api/client';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import { EmptyState, Loading, LoadError } from '@/components/ui/feedback';
import { Field, Input, Select } from '@/components/ui/form';
import { PageHeader, Pagination } from '@/components/ui/layout';
import { cn } from '@/lib/cn';
import { formText } from '@/lib/form-text';
import { count } from '@/lib/format';
import { usePageMeta } from '@/lib/page';
import { categoryName, useCategories } from './category';
import { CitySelect } from './city-select';
import { ProviderGrid } from './provider-card';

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
