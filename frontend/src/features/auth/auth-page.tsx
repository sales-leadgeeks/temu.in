import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { useSearchParams } from 'react-router';
import { api } from '@/api/client';
import { Nota, NotaLine, NotaLines } from '@/components/nota';
import { loadDraft } from '@/features/booking/draft';
import { cn } from '@/lib/cn';
import { formatDate, rupiah } from '@/lib/format';
import { usePageMeta } from '@/lib/page';

/** The booking somebody was making when they were asked to sign in, from the address they return to. */
function useStarted() {
  const [params] = useSearchParams();
  const found = /^\/p\/([a-z0-9-]+)\/book\?(.*)$/.exec(params.get('next') ?? '');
  const [, slug = '', search] = found ?? [];
  const choice = new URLSearchParams(search);
  const { data } = api.useQuery('get', '/api/providers/{providerId}', { params: { path: { providerId: slug } } }, { enabled: slug !== '', staleTime: 300_000 });
  const service = data?.provider.services.find((s) => s.id === choice.get('service'));
  if (!data || !service) return undefined;
  const date = choice.get('date');
  return { provider: data.provider, service, name: loadDraft(data.provider.id).name, when: date && /^\d{4}-\d{2}-\d{2}$/.test(date) ? [formatDate(date, 'short'), choice.get('time')?.replace('-', '–')].filter(Boolean).join('\n') : undefined };
}

/** One question, and beside it what was filled in before. It is still there afterwards. */
export function AuthPage({ title, intro, children }: { title: string; intro?: ReactNode; children: ReactNode }) {
  const { t } = useTranslation();
  usePageMeta({ title });
  const started = useStarted();
  return (
    <main className={cn('sheet grid items-start gap-x-20 gap-y-12 pt-10 sm:pt-16', started ? 'max-w-[60rem] lg:grid-cols-[26rem_1fr]' : 'max-w-[30rem]')}>
      <div className="grid gap-7">
        <div>
          <h1 className="type-title">{title}</h1>
          {intro && <p className="mt-2 text-soft">{intro}</p>}
        </div>
        {children}
      </div>
      {started && (
        <Nota title={started.provider.business_name} className="arrives">
          <NotaLines>
            <NotaLine label={t('booking.service')} value={started.service.name} />
            {started.when && <NotaLine label={t('booking.time')} value={`${started.when} ${started.provider.timezone_label}`} />}
            {started.name && <NotaLine label={t('booking.forName')} value={started.name} />}
            <NotaLine total label={t('booking.total')} value={started.service.price ? rupiah(started.service.price) : t('common.free')} />
          </NotaLines>
        </Nota>
      )}
    </main>
  );
}
