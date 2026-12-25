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
    <article className="grid gap-2 border-b py-5">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
        <h3 className="font-bold">{review.author_name || t('review.someone')}</h3>
        <Stars value={review.rating} />
        <span className="type-small text-soft">{formatInstant(review.created_at)}</span>
      </div>
      {review.comment && <p className="measure whitespace-pre-line">{review.comment}</p>}
      {review.reply && (
        <div className="measure mt-1 ml-5 border-t pt-2">
          <p className="type-label">{t('review.replyFrom')}</p>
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
    <div>
      {/* A distribution of two reviews says less than the two reviews. */}
      {data.rating_count >= 5 && (
        <div className="flex flex-wrap items-center gap-x-10 gap-y-4 border-b pb-5">
          <p>
            <span className="block text-6xl leading-none font-bold font-stretch-[78%] text-print">{decimal(data.rating_avg)}</span>
            <span className="text-soft">{t('review.count', { count: data.rating_count })}</span>
          </p>
          <ul className="grid max-w-md flex-1 basis-60">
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
                    className="group type-figure grid min-h-8 w-full grid-cols-[1rem_1fr_2rem] items-center gap-3 px-1 hover:bg-tint aria-pressed:bg-pen aria-pressed:text-on-pen"
                  >
                    <span className="sr-only">{t('review.filter', { count: stars, total: n })}</span>
                    <span aria-hidden>{stars}</span>
                    <span aria-hidden className="h-px bg-rule">
                      <span className="block h-1.5 -translate-y-[3px] bg-print group-aria-pressed:bg-on-pen" style={{ width: `${(n / data.rating_count) * 100}%` }} />
                    </span>
                    <span aria-hidden className="text-right">
                      {count(n)}
                    </span>
                  </button>
                </li>
              );
            })}
          </ul>
        </div>
      )}
      {data.reviews.map((r) => (
        <ReviewItem key={r.id} review={r}>
          {actions?.(r)}
        </ReviewItem>
      ))}
      {data.reviews.length === 0 && <p className="border-b py-5">{t('review.noneWithRating')}</p>}
      <Pagination meta={data.pagination} onPage={setPage} />
    </div>
  );
}
