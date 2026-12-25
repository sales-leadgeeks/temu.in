import { useTranslation } from 'react-i18next';
import { Link, useViewTransitionState } from 'react-router';
import type { Schemas } from '@/api/client';
import { Rating } from '@/components/rating';
import { rupiah } from '@/lib/format';
import { categoryName } from './category';
import { CategoryIcon } from './category-tiles';
import { ProviderPhoto } from './provider-list';

function Row({ provider }: { provider: Schemas['ProviderCard'] }) {
  const { t } = useTranslation();
  const address = `/p/${provider.slug}`;
  // The name of the business is on both pages, so it travels from one to the other.
  const travelling = useViewTransitionState(address);
  return (
    <article className="group relative grid grid-cols-[auto_1fr] items-center gap-x-4 gap-y-1.5 sm:grid-cols-[auto_1fr_auto] rounded-[14px] px-3 py-3.5 transition-colors duration-(--t-tap) hover:bg-[rgb(255_255_255/0.75)] sm:px-4 dark:hover:bg-[rgb(255_255_255/0.08)]">
      {provider.photo ? <ProviderPhoto photo={provider.photo} size="small" className="size-13 rounded-[17px]" /> : <CategoryIcon slug={provider.category.slug} />}
      <div className="min-w-0">
        <h3 className="type-name">
          {/* The whole row is the link's target; screen readers hear one link. */}
          <Link to={address} state={{ provider }} viewTransition className="group-hover:text-pen after:absolute after:inset-0 after:rounded-[14px]" style={travelling ? { viewTransitionName: 'business' } : undefined}>
            {provider.business_name}
          </Link>
        </h3>
        <p className="text-soft">{[categoryName(provider.category), provider.city || t('discovery.cityUnknown')].join(', ')}</p>
      </div>
      <div className="flex items-baseline justify-between gap-x-3 max-sm:col-start-2 sm:grid sm:justify-items-end sm:gap-0.5">
        <Rating average={provider.rating_avg} total={provider.rating_count} />
        <p>
          {provider.price_from === 0 ? (
            t('discovery.freeAvailable')
          ) : (
            <>
              <span className="type-small text-soft max-sm:sr-only">{t('discovery.fromLabel')} </span>
              <span className="type-figure text-[1.0625rem]">{rupiah(provider.price_from)}</span>
            </>
          )}
        </p>
      </div>
    </article>
  );
}

/** The best rated businesses, in the well of a card. */
export function TopRated({ providers }: { providers: Schemas['ProviderCard'][] }) {
  return (
    <ul className="grid gap-0.5">
      {providers.map((p) => (
        <li key={p.id}>
          <Row provider={p} />
        </li>
      ))}
    </ul>
  );
}
