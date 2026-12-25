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
    <main className="mx-auto max-w-prose px-4 py-10">
      <h1 className="text-3xl font-extrabold tracking-tight sm:text-4xl">{title}</h1>
      <p className="mt-3 text-lg text-ink-soft">{t(`legal.${document}Intro`)}</p>
      <Alert tone="warning" className="mt-6">
        {t('legal.draft')}
      </Alert>
      {sections.map((section) => (
        <section key={section.title} className="mt-8 grid gap-3">
          <h2 className="text-xl font-bold">{section.title}</h2>
          {section.body.map((paragraph) => (
            <p key={paragraph}>{paragraph}</p>
          ))}
        </section>
      ))}
      {support && (
        <section className="mt-8 grid gap-3">
          <h2 className="text-xl font-bold">{t('legal.contact')}</h2>
          <p>
            {t('legal.contactBody')}{' '}
            <a href={`mailto:${support}`} className="font-semibold break-all text-brand hover:underline">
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
