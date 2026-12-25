import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { errorCode } from '@/api/errors';
import { cn } from '@/lib/cn';
import { Button } from './button';

/** The sentence for a failure, in the reader's language. */
export function useErrorText() {
  const { t, i18n } = useTranslation();
  return (error: unknown): string => {
    const code = errorCode(error);
    return i18n.exists(`errors.${code}`) ? t(`errors.${code}` as 'errors.unknown') : t('errors.unknown');
  };
}

const tones = { info: 'bg-tint', success: 'bg-tint', warning: 'bg-mark text-ink', error: 'bg-num-tint' } as const;

interface AlertProps {
  tone?: keyof typeof tones;
  title?: ReactNode;
  children?: ReactNode;
  action?: ReactNode;
  /** The words change all the time, such as a countdown, and must not be read out each time. */
  silent?: boolean;
  className?: string;
}

/** A note on the form. It appears where the thing happened, not over the page. */
export function Alert({ tone = 'info', title, children, action, silent, className }: AlertProps) {
  return (
    <div role={silent ? undefined : tone === 'error' ? 'alert' : 'status'} className={cn('flex flex-wrap items-center gap-x-6 gap-y-3 px-4 py-3.5', tones[tone], className)}>
      <div className="min-w-0 flex-1 basis-60">
        {title && <p className={cn('font-bold', tone === 'error' && 'text-num')}>{title}</p>}
        {children && <div>{children}</div>}
      </div>
      {action}
    </div>
  );
}

/** Reports a failed action. Renders nothing while there is no error. */
export function ErrorAlert({ error, className }: { error: unknown; className?: string }) {
  const text = useErrorText();
  if (!error) return null;
  return (
    <Alert tone="error" className={cn('arrives', className)}>
      {text(error)}
    </Alert>
  );
}

/** Replaces content that could not be loaded. */
export function LoadError({ error, retry }: { error: unknown; retry?: () => void }) {
  const { t } = useTranslation();
  const text = useErrorText();
  return (
    <Alert
      tone="error"
      title={t('common.loadFailed')}
      action={
        retry && (
          <Button variant="secondary" size="sm" onClick={retry}>
            {t('common.retry')}
          </Button>
        )
      }
    >
      {text(error)}
    </Alert>
  );
}

/** A form nobody has filled in yet: what will stand here, one thing to do, and empty lines. */
export function EmptyState({ title, children, action, lines = 2 }: { title: ReactNode; children?: ReactNode; action?: ReactNode; lines?: number }) {
  return (
    <div className="border-t-2 border-print">
      <div className="grid justify-items-start gap-2 border-b py-6">
        <p className="type-name">{title}</p>
        {children && <div className="measure text-soft">{children}</div>}
        {action && <div className="mt-2 flex flex-wrap gap-3">{action}</div>}
      </div>
      {Array.from({ length: lines }, (_, i) => (
        <div key={i} aria-hidden className="h-12 border-b" />
      ))}
    </div>
  );
}

/** Empty lines in the size of what is on its way, with one announcement for screen readers. */
export function Loading({ rows = 3, className }: { rows?: number; className?: string }) {
  const { t } = useTranslation();
  return (
    <div role="status" className="border-t-2 border-print text-pen">
      <span className="sr-only">{t('common.loading')}</span>
      {Array.from({ length: rows }, (_, i) => (
        <div key={i} aria-hidden className={cn('h-20 border-b', i === 0 && 'running', className)}>
          {i === 0 && <span className="late block py-3 text-soft">{t('common.loading')}</span>}
        </div>
      ))}
    </div>
  );
}

/** Before the code of the first page is there: its ground already, and for the front page the card its header will be on. */
export function FirstLoading() {
  const { t } = useTranslation();
  if (window.location.pathname !== '/') return <PageLoading />;
  return (
    <div role="status" className="ls-ground min-h-screen [font-family:system-ui]">
      <span className="sr-only">{t('common.loading')}</span>
      <div aria-hidden className="sheet pt-6">
        <div className="ls-card h-15 rounded-full" />
      </div>
    </div>
  );
}

/** As tall as the screen, so that the footer does not jump when the page arrives. */
export function PageLoading() {
  const { t } = useTranslation();
  return (
    // Set in our own typeface, even this empty form would fetch it before the code of the page.
    <div role="status" className="sheet min-h-dvh pt-12 [font-family:system-ui]">
      <span className="sr-only">{t('common.loading')}</span>
      <div aria-hidden className="running h-14 max-w-md border-b-2 border-print text-pen" />
      {Array.from({ length: 5 }, (_, i) => (
        <div key={i} aria-hidden className="h-16 border-b" />
      ))}
    </div>
  );
}
