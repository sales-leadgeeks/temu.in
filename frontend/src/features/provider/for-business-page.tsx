import { ChevronDown } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { Nota, NotaLine, NotaLines } from '@/components/nota';
import { Button } from '@/components/ui/button';
import { usePageMeta } from '@/lib/page';
import { useSession } from '@/lib/session';

export function ForBusinessPage() {
  const { t } = useTranslation();
  usePageMeta({ title: t('business.title'), description: t('business.lead'), index: true });
  const hasProvider = useSession((s) => s.account?.has_provider);
  const lines = [
    [t('booking.time'), t('business.calendarTitle'), t('business.calendar')],
    [t('booking.total'), t('business.paymentTitle'), t('business.payment')],
    [t('booking.forName'), t('business.walkinTitle'), t('business.walkin')],
    [t('provider.nav.reports'), t('business.reportsTitle'), t('business.reports')]
  ];
  const questions = (['cost', 'approval', 'refund', 'payout'] as const).map((k) => [k, t(`business.q.${k}`), t(`business.a.${k}`)]);
  return (
    <main className="sheet grid gap-20 pt-10 sm:pt-14 md:gap-24">
      <div className="grid items-center gap-x-16 gap-y-12 lg:grid-cols-[1fr_28rem]">
        <div className="grid justify-items-start gap-6">
          <h1 className="type-display max-w-[14ch]">{t('business.title')}</h1>
          <p className="max-w-[46ch] text-lg text-soft">{t('business.lead')}</p>
          <Button asChild size="lg" className="mt-2">
            <Link to={hasProvider ? '/dashboard' : '/dashboard/apply'}>{hasProvider ? t('business.open') : t('business.apply')}</Link>
          </Button>
        </div>
        {/* The copy the business gets. Each promise stands on the line it is about. */}
        <Nota title={t('business.copy')} copy="pink" copies={1}>
          <NotaLines>
            {lines.map(([label, title, text]) => (
              <NotaLine key={label} label={label} value={title} note={text} />
            ))}
          </NotaLines>
        </Nota>
      </div>
      <section aria-labelledby="questions" className="grid items-start gap-x-16 gap-y-6 lg:grid-cols-[1fr_2fr]">
        <h2 id="questions" className="type-title">
          {t('business.questions')}
        </h2>
        <div className="border-t-2 border-print">
          {questions.map(([key, question, answer]) => (
            <details key={key} className="folds group border-b">
              <summary className="flex min-h-14 items-center justify-between gap-4 py-3 text-lg font-bold hover:text-pen">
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
