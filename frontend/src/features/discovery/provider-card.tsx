import { MapPin } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import type { Schemas } from '@/api/client';
import { Rating } from '@/components/rating';
import { cn } from '@/lib/cn';
import { rupiah } from '@/lib/format';
import { categoryName } from './category';

/** The picture of a business, or its initials printed like a calendar number. */
export function ProviderPhoto({ photo, name, size = 'medium', eager, className }: { photo?: Schemas['Photo']; name: string; size?: 'small' | 'medium' | 'large'; eager?: boolean; className?: string }) {
  if (photo) {
    return (
      <img
        src={photo[`${size}_url`]}
        srcSet={`${photo.small_url} 320w, ${photo.medium_url} 960w, ${photo.large_url} 1600w`}
        sizes={{ small: '160px', medium: '(min-width: 640px) 340px, 100vw', large: '(min-width: 1024px) 700px, 100vw' }[size]}
        width={photo.width}
        height={photo.height}
        alt=""
        loading={eager ? 'eager' : 'lazy'}
        fetchPriority={eager ? 'high' : undefined}
        className={cn('object-cover', className)}
      />
    );
  }
  const initials = name
    .split(/\s+/)
    .slice(0, 2)
    .map((word) => word.charAt(0).toUpperCase())
    .join('');
  return (
    <div aria-hidden className={cn('grid place-items-center bg-brand-soft font-numeral text-5xl text-brand', className)}>
      {initials}
    </div>
  );
}

export function ProviderCard({ provider, eager, heading: Heading = 'h2' }: { provider: Schemas['ProviderCard']; eager?: boolean; heading?: 'h2' | 'h3' }) {
  const { t } = useTranslation();
  return (
    <article className="relative grid grid-cols-[7rem_1fr] overflow-hidden rounded-2xl border bg-surface transition-shadow focus-within:shadow-sheet hover:shadow-sheet sm:grid-cols-1">
      <ProviderPhoto photo={provider.photo} name={provider.business_name} eager={eager} className="h-full min-h-32 w-full sm:aspect-[16/10] sm:h-auto" />
      <div className="grid content-start gap-1 p-4">
        <p className="text-sm text-ink-soft">{categoryName(provider.category)}</p>
        <Heading className="text-lg leading-snug font-bold">
          {/* The whole card is the link's target; screen readers hear one link. */}
          <Link to={`/p/${provider.slug}`} className="after:absolute after:inset-0">
            {provider.business_name}
          </Link>
        </Heading>
        <p className="flex items-center gap-1 text-sm text-ink-soft">
          <MapPin className="size-4 shrink-0" aria-hidden />
          {provider.city || t('discovery.cityUnknown')}
        </p>
        <Rating average={provider.rating_avg} total={provider.rating_count} />
        <p className="mt-1 text-[0.95rem]">{provider.price_from === 0 ? t('discovery.freeAvailable') : t('discovery.from', { price: rupiah(provider.price_from) })}</p>
      </div>
    </article>
  );
}

/** `heading` is one level below the title above the grid. */
export function ProviderGrid({ providers, eager = 0, heading }: { providers: Schemas['ProviderCard'][]; eager?: number; heading?: 'h2' | 'h3' }) {
  return (
    <ul className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
      {providers.map((p, i) => (
        <li key={p.id} className="grid">
          <ProviderCard provider={p} eager={i < eager} heading={heading} />
        </li>
      ))}
    </ul>
  );
}
