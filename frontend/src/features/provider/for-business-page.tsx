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
  const action = (
    <Button asChild size="lg">
      <Link to={hasProvider ? '/dashboard' : '/dashboard/apply'}>{hasProvider ? t('business.open') : t('business.apply')}</Link>
    </Button>
  );
  return (
    <main>
      <section className="border-b bg-brand-soft">
        <div className="mx-auto grid max-w-6xl justify-items-start gap-5 px-4 py-14">
          <h1 className="max-w-3xl text-4xl leading-[1.08] font-extrabold tracking-tight sm:text-5xl">{t('business.title')}</h1>
          <p className="max-w-2xl text-lg text-ink-soft">{t('business.lead')}</p>
          {action}
        </div>
      </section>
      <div className="mx-auto grid max-w-6xl gap-14 px-4 py-12">
        <dl className="grid gap-x-10 gap-y-8 sm:grid-cols-2">
          {points.map(([key, title, text]) => (
            <div key={key} className="border-t-4 border-brand pt-4">
              <dt className="text-xl font-bold">{title}</dt>
              <dd className="mt-1 text-ink-soft">{text}</dd>
            </div>
          ))}
        </dl>
        <section aria-labelledby="questions">
          <h2 id="questions" className="mb-4 text-2xl font-extrabold tracking-tight">
            {t('business.questions')}
          </h2>
          <div className="grid gap-2">
            {questions.map(([key, question, answer]) => (
              <details key={key} className="rounded-xl border bg-surface">
                <summary className="min-h-11 cursor-pointer px-4 py-3 font-semibold">{question}</summary>
                <p className="px-4 pb-4 text-ink-soft">{answer}</p>
              </details>
            ))}
          </div>
        </section>
        <div>{action}</div>
      </div>
    </main>
  );
}
