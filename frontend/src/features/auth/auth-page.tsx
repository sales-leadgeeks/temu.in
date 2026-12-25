import { Suspense, type ReactNode } from 'react';
import { useSearchParams } from 'react-router';
import { cn } from '@/lib/cn';
import { optional } from '@/lib/optional';
import { usePageMeta } from '@/lib/page';

const Started = optional(() => import('./started').then((m) => m.Started));

/** One question. Whoever comes from a booking sees beside it what was filled in before. */
export function AuthPage({ title, intro, children }: { title: string; intro?: ReactNode; children: ReactNode }) {
  usePageMeta({ title });
  const [params] = useSearchParams();
  const booking = /^\/p\/([a-z0-9-]+)\/book\?(.*)$/.exec(params.get('next') ?? '');
  return (
    <main className={cn('sheet grid items-start gap-x-20 gap-y-12 pt-10 sm:pt-16', booking ? 'max-w-[60rem] lg:grid-cols-[26rem_1fr]' : 'max-w-[30rem]')}>
      <div className="grid gap-7">
        <div>
          <h1 className="type-title">{title}</h1>
          {intro && <p className="mt-2 text-soft">{intro}</p>}
        </div>
        {children}
      </div>
      {booking && (
        <Suspense>
          <Started slug={booking[1]} search={booking[2]} />
        </Suspense>
      )}
    </main>
  );
}
