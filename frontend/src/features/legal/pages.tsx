import { useTranslation } from 'react-i18next';
import { Alert } from '@/components/ui/feedback';
import { useFeatures } from '@/lib/features';
import { usePageMeta } from '@/lib/page';

/** The documents live in the translations as sections with paragraphs. */
function LegalPage({ document }: { document: 'privacy' | 'terms' | 'refunds' }) {
  const { t } = useTranslation();
  const title = t(`legal.${document}`);
  const support = useFeatures()?.support_email;
  usePageMeta({ title, description: t(`legal.${document}Intro`), index: true });
  const sections = t(`legal.${document}Sections`, { returnObjects: true }) as { title: string; body: string[] }[];
  return (
    <main className="sheet max-w-[46rem] pt-8 sm:pt-12">
      <h1 className="type-title">{title}</h1>
      <p className="measure mt-3 text-lg text-soft">{t(`legal.${document}Intro`)}</p>
      <Alert tone="warning" className="mt-6">
        {t('legal.draft')}
      </Alert>
      {sections.map((section) => (
        <section key={section.title} className="mt-12 grid gap-3">
          <h2 className="type-heading border-b-2 border-print pb-2.5">{section.title}</h2>
          {section.body.map((paragraph) => (
            <p key={paragraph} className="measure">{paragraph}</p>
          ))}
        </section>
      ))}
      {support && (
        <section className="mt-12 grid gap-3">
          <h2 className="type-heading border-b-2 border-print pb-2.5">{t('legal.contact')}</h2>
          <p>
            {t('legal.contactBody')}{' '}
            <a href={`mailto:${support}`} className="link break-all">
              {support}
            </a>
          </p>
        </section>
      )}
    </main>
  );
}

export function PrivacyPage() {
  return <LegalPage document="privacy" />;
}

export function TermsPage() {
  return <LegalPage document="terms" />;
}

export function RefundsPage() {
  return <LegalPage document="refunds" />;
}
