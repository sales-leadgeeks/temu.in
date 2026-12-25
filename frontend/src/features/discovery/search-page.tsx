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
import { ProviderList } from './provider-list';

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
  const active = ['category', 'min_price', 'max_price', 'min_rating'].filter((k) => params.get(k)).length;
  const category = categories.find((c) => c.slug === query.category);
  const title = [query.q ? t('discovery.resultsFor', { q: query.q }) : category ? categoryName(category) : t('discovery.allProviders'), query.city && t('discovery.inCity', { city: query.city })].filter(Boolean).join(' ');
  usePageMeta({ title, description: t('discovery.searchDescription', { what: title }), index: !params.get('q') });

  const filters = (
    <>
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
      <fieldset>
        <legend className="type-label pb-1">{t('discovery.price')}</legend>
        <div className="grid grid-cols-2 gap-3">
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
    </>
  );
  const clear = active > 0 && (
    <Button variant="quiet" className="justify-self-start" onClick={() => set({ category: '', min_price: '', max_price: '', min_rating: '' })}>
      {t('discovery.clear')}
    </Button>
  );
  const order = (
    <Field label={t('discovery.sort')}>
      {(p) => (
        <Select {...p} value={sort} onChange={(e) => set({ sort: e.target.value })}>
          {sorts.map((s) => (
            <option key={s} value={s}>
              {t(`discovery.sorts.${s}`)}
            </option>
          ))}
        </Select>
      )}
    </Field>
  );

  return (
    <main className="sheet pt-8 sm:pt-12">
      <PageHeader title={title} className="mb-6">
        <span className="block min-h-6">{result.data && t('discovery.found', { count: result.data.pagination.total })}</span>
      </PageHeader>
      <div className="grid grid-cols-2 items-end gap-x-5 gap-y-4 lg:grid-cols-4">
        <form
          role="search"
          className="col-span-2 grid grid-cols-[1fr_auto] items-end gap-3 lg:col-span-3"
          onSubmit={(event) => {
            event.preventDefault();
            set({ q: formText(event.currentTarget, 'q') });
          }}
        >
          <Field label={t('discovery.what')}>
            {(p) => <Input {...p} key={query.q} name="q" type="search" maxLength={100} defaultValue={query.q} placeholder={t('discovery.whatPlaceholder')} />}
          </Field>
          <Button type="submit" className="min-h-12">
            {t('discovery.search')}
          </Button>
        </form>
        <Field label={t('discovery.where')}>{(p) => <CitySelect {...p} onlyUsed placeholder={t('discovery.anyCity')} value={query.city ?? ''} onChange={(e) => set({ city: e.target.value })} />}</Field>
        <Button variant="secondary" className="min-h-12 lg:hidden" onClick={() => setOpen(true)}>
          {active ? t('discovery.filtersActive', { count: active }) : t('discovery.filters')}
        </Button>
        <div role="group" aria-label={t('discovery.filters')} className="col-span-4 grid grid-cols-4 gap-x-5 max-lg:hidden">
          {filters}
          {order}
        </div>
        {clear && <div className="col-span-4 max-lg:hidden">{clear}</div>}
      </div>
      <div className="mt-7 lg:mt-10">
        {result.isPending && <Loading rows={4} className="h-21" />}
        {result.error && <LoadError error={result.error} retry={() => void result.refetch()} />}
        {result.data &&
          (result.data.providers.length > 0 ? (
            <div className={cn('transition-opacity duration-(--t-state)', result.isPlaceholderData && 'opacity-55')}>
              <ProviderList providers={result.data.providers} eager={3} />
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
      <Dialog open={open} onClose={() => setOpen(false)} title={t('discovery.filters')} footer={<Button onClick={() => setOpen(false)}>{t('discovery.showResults', { count: result.data?.pagination.total ?? 0 })}</Button>}>
        {filters}
        {order}
        {clear}
      </Dialog>
    </main>
  );
}
