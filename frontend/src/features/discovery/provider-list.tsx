import { useTranslation } from 'react-i18next';
import { Link, useViewTransitionState } from 'react-router';
import type { Schemas } from '@/api/client';
import { Rating } from '@/components/rating';
import { cn } from '@/lib/cn';
import { rupiah } from '@/lib/format';
import { categoryName } from './category';

export function ProviderPhoto({ photo, size = 'medium', eager, className }: { photo: Schemas['Photo']; size?: 'small' | 'medium' | 'large'; eager?: boolean; className?: string }) {
  return (
    <img
      src={photo[`${size}_url`]}
      srcSet={`${photo.small_url} 320w, ${photo.medium_url} 960w, ${photo.large_url} 1600w`}
      sizes={{ small: '96px', medium: '(min-width: 640px) 340px, 100vw', large: '(min-width: 1024px) 700px, 100vw' }[size]}
      width={photo.width}
      height={photo.height}
      alt=""
      loading={eager ? 'eager' : 'lazy'}
      fetchPriority={eager ? 'high' : undefined}
      className={cn('object-cover', className)}
    />
  );
}

function ProviderRow({ provider, eager, heading: Heading }: { provider: Schemas['ProviderCard']; eager?: boolean; heading: 'h2' | 'h3' }) {
  const { t } = useTranslation();
  const address = `/p/${provider.slug}`;
  // The name of the business is on both pages, so it travels from one to the other.
  const travelling = useViewTransitionState(address);
  return (
    <article className="group relative grid grid-cols-[1fr_auto] items-baseline gap-x-5 gap-y-0.5 border-b py-4 transition-colors duration-(--t-tap) hover:bg-tint sm:grid-cols-[1fr_6.5rem_10rem]">
      <div className={cn('min-w-0', provider.photo && 'grid grid-cols-[4rem_1fr] items-center gap-4 self-center')}>
        {provider.photo && <ProviderPhoto photo={provider.photo} size="small" eager={eager} className="size-16" />}
        <div className="min-w-0">
          <Heading className="type-name">
            {/* The whole row is the link's target; screen readers hear one link. */}
            <Link to={address} state={{ provider }} viewTransition className="group-hover:text-pen after:absolute after:inset-0" style={travelling ? { viewTransitionName: 'business' } : undefined}>
              {provider.business_name}
            </Link>
          </Heading>
          <p className="text-soft">{[categoryName(provider.category), provider.city || t('discovery.cityUnknown')].join(', ')}</p>
        </div>
      </div>
      <Rating average={provider.rating_avg} total={provider.rating_count} className="max-sm:order-3" />
      <p className="text-right max-sm:self-start">
        {provider.price_from === 0 ? (
          t('discovery.freeAvailable')
        ) : (
          <>
            <span className="text-[0.9375rem] text-soft">{t('discovery.fromLabel')} </span>
            <span className="type-figure text-[1.0625rem]">{rupiah(provider.price_from)}</span>
          </>
        )}
      </p>
    </article>
  );
}

/** Businesses under each other, so that price, city and rating can be compared by running down a column. `heading` is one level below the title above the list. */
export function ProviderList({ providers, eager = 0, heading = 'h2', className }: { providers: Schemas['ProviderCard'][]; eager?: number; heading?: 'h2' | 'h3'; className?: string }) {
  return (
    <ul className={cn('border-t-2 border-print', className)}>
      {providers.map((p, i) => (
        <li key={p.id}>
          <ProviderRow provider={p} eager={i < eager} heading={heading} />
        </li>
      ))}
    </ul>
  );
}
