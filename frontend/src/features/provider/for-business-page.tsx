import { ChevronDown } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { Button } from '@/components/ui/button';
import { usePageMeta } from '@/lib/page';
import { useSession } from '@/lib/session';

export function ForBusinessPage() {
  const { t } = useTranslation();
  usePageMeta({ title: t('business.title'), description: t('business.lead'), index: true });
  const hasProvider = useSession((s) => s.account?.has_provider);
  const points = (['calendar', 'payment', 'walkin', 'reports'] as const).map((k) => [k, t(`business.${k}Title`), t(`business.${k}`)]);
  const questions = (['cost', 'approval', 'refund', 'payout'] as const).map((k) => [k, t(`business.q.${k}`), t(`business.a.${k}`)]);
  return (
    <main className="sheet grid gap-20 pt-10 sm:pt-14 md:gap-24">
      <div className="grid justify-items-start gap-6">
        <h1 className="type-display max-w-[14ch]">{t('business.title')}</h1>
        <p className="max-w-[46ch] text-lg text-soft">{t('business.lead')}</p>
        <Button asChild size="lg" className="mt-2">
          <Link to={hasProvider ? '/dashboard' : '/dashboard/apply'}>{hasProvider ? t('business.open') : t('business.apply')}</Link>
        </Button>
      </div>
      {/* The copy the business gets, with what it can count on. */}
      <dl data-copy="pink" className="grid border-[1.5px] border-print bg-ground text-ink sm:grid-cols-2">
        {points.map(([key, title, text]) => (
          <div key={key} className="border-rule px-5 py-6 not-first:border-t sm:px-7 sm:even:border-l sm:nth-2:border-t-0">
            <dt className="type-heading">{title}</dt>
            <dd className="measure mt-1.5">{text}</dd>
          </div>
        ))}
      </dl>
      <section aria-labelledby="questions" className="grid items-start gap-x-16 gap-y-6 lg:grid-cols-[1fr_2fr]">
        <h2 id="questions" className="type-title">
          {t('business.questions')}
        </h2>
        <div className="border-t-2 border-print">
          {questions.map(([key, question, answer]) => (
            <details key={key} className="folds group border-b">
              <summary className="flex min-h-14 items-center justify-between gap-4 py-3 text-lg font-[640] hover:text-pen">
                {question}
                <ChevronDown className="size-5 shrink-0 transition-transform duration-(--t-state) group-open:rotate-180" aria-hidden />
              </summary>
              <p className="measure pb-5">{answer}</p>
            </details>
          ))}
        </div>
      </section>
    </main>
  );
}
