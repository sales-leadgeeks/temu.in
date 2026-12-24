import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { api, type Schemas } from '@/api/client';
import { Stars } from '@/components/rating';
import { EmptyState, Loading, LoadError } from '@/components/ui/feedback';
import { Pagination } from '@/components/ui/layout';
import { count, decimal, formatInstant } from '@/lib/format';

export function ReviewItem({ review, children }: { review: Schemas['Review']; children?: React.ReactNode }) {
  const { t } = useTranslation();
  return (
    <article className="grid gap-2 rounded-2xl border bg-surface p-4">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <Stars value={review.rating} />
        <h3 className="font-semibold">{review.author_name || t('review.someone')}</h3>
        <span className="text-sm text-ink-soft">{formatInstant(review.created_at)}</span>
      </div>
      {review.comment && <p className="whitespace-pre-line">{review.comment}</p>}
      {review.reply && (
        <div className="rounded-lg bg-sunken p-3">
          <p className="text-sm font-semibold">{t('review.replyFrom')}</p>
          <p className="whitespace-pre-line">{review.reply}</p>
        </div>
      )}
      {children}
    </article>
  );
}

export function ReviewList({ providerId, own, actions }: { providerId: string; own?: boolean; actions?: (review: Schemas['Review']) => React.ReactNode }) {
  const { t } = useTranslation();
  const [page, setPage] = useState(1);
  const [rating, setRating] = useState<number>();
  const { data, error, isPending, refetch } = api.useQuery(
    'get',
    // The owner also sees them while the business is not public.
    own ? '/api/providers/{providerId}/own-reviews' : '/api/providers/{providerId}/reviews',
    { params: { path: { providerId }, query: { page, limit: 10, rating } } },
    { placeholderData: (previous) => previous }
  );
  if (isPending) return <Loading />;
  if (error) return <LoadError error={error} retry={() => void refetch()} />;
  if (data.rating_count === 0) return <EmptyState title={t('review.emptyTitle')}>{t('review.emptyBody')}</EmptyState>;
  return (
    <div className="grid gap-4">
      <div className="flex flex-wrap items-center gap-6 rounded-2xl border bg-surface p-4">
        <p className="text-center">
          <span className="block font-numeral text-5xl">{decimal(data.rating_avg)}</span>
          <span className="text-sm text-ink-soft">{t('review.count', { count: data.rating_count })}</span>
        </p>
        <ul className="grid flex-1 basis-52 gap-1">
          {[5, 4, 3, 2, 1].map((stars) => {
            const n = data.distribution[stars - 1];
            return (
              <li key={stars}>
                <button
                  type="button"
                  aria-pressed={rating === stars}
                  onClick={() => {
                    setRating(rating === stars ? undefined : stars);
                    setPage(1);
                  }}
                  className="grid w-full grid-cols-[1rem_1fr_2.5rem] items-center gap-2 rounded px-1 py-0.5 text-sm hover:bg-sunken aria-pressed:bg-brand-soft"
                >
                  <span className="sr-only">{t('review.filter', { count: stars, total: n })}</span>
                  <span aria-hidden>{stars}</span>
                  <span aria-hidden className="h-2 overflow-hidden rounded-full bg-sunken">
                    <span className="block h-full bg-sun" style={{ width: `${(n / data.rating_count) * 100}%` }} />
                  </span>
                  <span aria-hidden className="text-right text-ink-soft">
                    {count(n)}
                  </span>
                </button>
              </li>
            );
          })}
        </ul>
      </div>
      {data.reviews.map((r) => (
        <ReviewItem key={r.id} review={r}>
          {actions?.(r)}
        </ReviewItem>
      ))}
      {data.reviews.length === 0 && <EmptyState title={t('review.noneWithRating')} />}
      <Pagination meta={data.pagination} onPage={setPage} />
    </div>
  );
}
