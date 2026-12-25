import { lazy, type ReactNode, Suspense, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useLocation, useParams } from 'react-router';
import { api, type Schemas } from '@/api/client';
import { ApiError } from '@/api/errors';
import { NotFoundPage } from '@/app/status-pages';
import { Rating } from '@/components/rating';
import { Button } from '@/components/ui/button';
import { EmptyState, Loading, LoadError } from '@/components/ui/feedback';
import { Facts, Section } from '@/components/ui/layout';
import { ReviewList } from '@/features/review/review-list';
import { cn } from '@/lib/cn';
import { useDuration } from '@/lib/duration';
import { formatDate, rupiah, today } from '@/lib/format';
import { usePageMeta } from '@/lib/page';
import { useWide } from '@/lib/wide';
import { categoryName } from './category';
import { FavoriteButton } from './favorite-button';
import { ProviderPhoto } from './provider-list';

type Provider = Schemas['ProviderPage'];

// Asks the server for free times itself, so its code does not hold up the page.
const QuickBooking = lazy(() => import('./next-free').then((m) => ({ default: m.QuickBooking })));

/** Only for businesses that have photos. Without them the price list comes first. */
function Gallery({ provider }: { provider: Provider }) {
  const { t } = useTranslation();
  const [shown, setShown] = useState(0);
  const photo = provider.photos[shown] ?? provider.photos[0];
  if (!photo) return null;
  return (
    <div className="grid gap-2">
      <ProviderPhoto key={photo.id} photo={photo} size="large" eager className="aspect-[16/9] w-full" />
      {provider.photos.length > 1 && (
        <ul className="relative flex gap-2 overflow-x-auto p-1">
          {provider.photos.map((p, i) => (
            <li key={p.id} className="shrink-0">
              <button type="button" aria-label={t('discovery.photo', { n: i + 1, total: provider.photos.length })} aria-pressed={i === shown} onClick={() => setShown(i)} className="block aria-pressed:outline-3 aria-pressed:outline-pen">
                <img src={p.small_url} alt="" width={80} height={60} loading="lazy" className="h-15 w-20 object-cover" />
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

function OpeningHours({ provider }: { provider: Provider }) {
  const { t } = useTranslation();
  const now = new Date(`${today(provider.timezone)}T00:00:00Z`).getUTCDay();
  return (
    <table className="w-full">
      <caption className="sr-only">{t('discovery.hours')}</caption>
      <tbody>
        {[1, 2, 3, 4, 5, 6, 0].map((day) => {
          const windows = provider.opening_hours.filter((h) => h.day_of_week === day);
          return (
            <tr key={day} className={cn('border-b align-top last:border-0', day === now && 'bg-tint font-bold')}>
              <th scope="row" className={cn('py-2 pr-4 text-left', day === now ? 'pl-2 font-bold' : 'font-normal', day === 0 && 'text-num')}>
                {formatDate(`2023-01-0${day + 1}`, 'weekday')}
              </th>
              <td className={cn('type-figure py-2 text-right text-[1.0625rem]', day === now && 'pr-2', windows.length === 0 && 'font-normal text-soft font-stretch-[100%]')}>{windows.length ? windows.map((w) => <div key={w.start_time}>{`${w.start_time}–${w.end_time}`}</div>) : t('discovery.closed')}</td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}

/** The heading is known from the list the visitor comes from, so it stands there while the rest is on its way. */
function Heading({ provider }: { provider: Schemas['ProviderCard'] }) {
  return (
    <header className="grid gap-3">
      {/* A long name says enough at the size of any other title. */}
      <h1 className={cn('type-title w-fit', provider.business_name.length < 28 && 'text-[clamp(2.125rem,1.3rem+3.4vw,3.75rem)] leading-none')} style={{ viewTransitionName: 'business' }}>
        {provider.business_name}
      </h1>
      <div className="flex flex-wrap items-baseline gap-x-5 gap-y-1">
        <p className="text-soft">
          <Link to={`/search?category=${provider.category.slug}`} viewTransition className="link">
            {categoryName(provider.category)}
          </Link>
          {provider.city && `, ${provider.city}`}
        </p>
        <Rating average={provider.rating_avg} total={provider.rating_count} />
      </div>
    </header>
  );
}

const page = 'sheet pt-8 sm:pt-12';

/** Something to look up, quieter than prices and reviews. */
function Detail({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section>
      <h2 className="border-b pb-1.5 font-bold text-print">{title}</h2>
      <div className="pt-2">{children}</div>
    </section>
  );
}

export function ProviderPage() {
  const { slug = '' } = useParams();
  const from = (useLocation().state as { provider?: Schemas['ProviderCard'] } | null)?.provider;
  const { data, error, isPending, refetch } = api.useQuery('get', '/api/providers/{providerId}', { params: { path: { providerId: slug } } });
  if (isPending) {
    return (
      <main className={cn(page, 'grid min-h-dvh content-start gap-10')}>
        {from?.slug === slug ? <Heading provider={from} /> : <div className="h-24" />}
        <Loading rows={4} />
      </main>
    );
  }
  if ((error as unknown) instanceof ApiError && (error as unknown as ApiError).status === 404) return <NotFoundPage />;
  if (error) {
    return (
      <main className={page}>
        <LoadError error={error} retry={() => void refetch()} />
      </main>
    );
  }
  return <Provider provider={data.provider} />;
}

/** The price list every shop has on its wall: what, how long, how much. */
function PriceList({ provider }: { provider: Provider }) {
  const { t } = useTranslation();
  const duration = useDuration();
  return (
    <ul className="-mt-4">
      {provider.services.map((s) => (
        <li key={s.id} className="grid grid-cols-[1fr_auto] items-baseline gap-x-5 border-b py-4 sm:grid-cols-[1fr_5rem_7rem_auto]">
          <div>
            <h3 className="type-name">{s.name}</h3>
            {s.description && <p className="measure text-soft">{s.description}</p>}
          </div>
          <span className="type-figure text-[1.0625rem] text-soft max-sm:order-3">{duration(s.duration)}</span>
          <strong className="type-figure text-right text-lg">{s.price ? rupiah(s.price) : t('common.free')}</strong>
          <Link to={`/p/${provider.slug}/book?service=${s.id}`} viewTransition aria-label={t('discovery.chooseTimeFor', { service: s.name })} className="link py-2 text-right max-sm:order-4">
            {t('discovery.chooseTime')}
          </Link>
        </li>
      ))}
    </ul>
  );
}

function Provider({ provider }: { provider: Provider }) {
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
  // On a phone every price has its own link, and two requests are saved.
  const wide = useWide();
  return (
    <main className={cn(page, 'max-lg:pb-16')}>
      <div className="grid items-start gap-x-16 gap-y-14 lg:grid-cols-[1fr_25rem] lg:grid-rows-[auto_1fr]">
        <div className="grid gap-8">
          <Heading provider={{ ...provider, price_from: 0, service_count: provider.services.length }} />
          {provider.description && <p className="measure text-lg whitespace-pre-line">{provider.description}</p>}
          <div className="flex flex-wrap items-center gap-3">
            {bookable && (
              // Beside the nota it is the second way to do the same, and looks like it.
              <Button asChild size="lg" className="lg:border-[1.5px] lg:border-print lg:bg-transparent lg:text-print lg:hover:bg-tint">
                <Link to={`/p/${provider.slug}/book`} viewTransition>
                  {t('discovery.book')}
                </Link>
              </Button>
            )}
            <FavoriteButton providerId={provider.id} />
          </div>
          <Gallery provider={provider} />
          <Section title={t('discovery.services')} className="mt-4">
            {bookable ? <PriceList provider={provider} /> : <EmptyState title={t('discovery.noServices')} lines={1} />}
          </Section>
        </div>

        <Section title={t('review.title')} className="lg:row-start-2">
          <ReviewList providerId={provider.id} />
        </Section>

        <aside className="grid gap-10 lg:col-start-2 lg:row-span-2 lg:row-start-1">
          {bookable && wide && (
            <Suspense fallback={<div className="h-104" />}>
              <QuickBooking provider={provider} />
            </Suspense>
          )}
          <Detail title={t('discovery.contact')}>
            <p>{[provider.address, provider.city].filter(Boolean).join(', ')}</p>
            <a
              href={`https://www.google.com/maps/search/?api=1&query=${encodeURIComponent(`${provider.business_name}, ${provider.address}, ${provider.city}`)}`}
              target="_blank"
              rel="noreferrer"
              className="link mr-6 inline-block py-2"
            >
              {t('discovery.openMap')}
            </a>
            {provider.phone && (
              <a href={`tel:${provider.phone.replace(/[^+\d]/g, '')}`} className="link inline-block py-2">
                {provider.phone}
              </a>
            )}
          </Detail>
          <Detail title={`${t('discovery.hours')}, ${provider.timezone_label}`}>
            <OpeningHours provider={provider} />
          </Detail>
          {provider.staff.length > 1 && (
            <Detail title={t('team.meet')}>
              <ul>
                {provider.staff.map((p) => (
                  <li key={p.id} className="border-b py-2 last:border-0">
                    <strong className="font-bold">{p.name}</strong>
                    <span className="block text-soft">
                      {provider.services
                        .filter((s) => p.service_ids.includes(s.id))
                        .map((s) => s.name)
                        .join(', ')}
                    </span>
                  </li>
                ))}
              </ul>
            </Detail>
          )}
          <Detail title={t('discovery.policies')}>
            <Facts
              items={[
                [t('discovery.notice'), rules.min_notice_minutes ? t('discovery.noticeValue', { duration: duration(rules.min_notice_minutes) }) : t('discovery.noNotice')],
                [t('discovery.advance'), t('discovery.advanceValue', { count: rules.max_advance_days })],
                [t('discovery.cancellation'), rules.cancellation_cutoff_hours ? t('discovery.cancellationValue', { duration: duration(rules.cancellation_cutoff_hours * 60) }) : t('discovery.cancellationAlways')]
              ]}
            />
          </Detail>
        </aside>
      </div>
    </main>
  );
}
