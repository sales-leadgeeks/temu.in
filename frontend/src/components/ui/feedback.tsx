import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { errorCode } from '@/api/errors';
import { cn } from '@/lib/cn';
import { Button } from './button';
import { Mark, type MarkKind } from './mark';

/** The sentence for a failure, in the reader's language. */
export function useErrorText() {
  const { t, i18n } = useTranslation();
  return (error: unknown): string => {
    const code = errorCode(error);
    return i18n.exists(`errors.${code}`) ? t(`errors.${code}` as 'errors.unknown') : t('errors.unknown');
  };
}

const tones: Record<'info' | 'success' | 'warning' | 'error', { mark?: MarkKind; style: string; markStyle?: string }> = {
  info: { style: 'bg-tint' },
  success: { mark: 'tick', style: 'bg-tint', markStyle: 'text-print' },
  warning: { mark: 'empty', style: 'bg-mark text-ink' },
  error: { mark: 'cross', style: 'bg-num-tint', markStyle: 'text-num' }
};

interface AlertProps {
  tone?: keyof typeof tones;
  title?: ReactNode;
  children?: ReactNode;
  action?: ReactNode;
  className?: string;
}

/** A note on the form. It appears where the thing happened, not over the page. */
export function Alert({ tone = 'info', title, children, action, className }: AlertProps) {
  const { mark, style, markStyle } = tones[tone];
  return (
    <div role={tone === 'error' ? 'alert' : 'status'} className={cn('arrives flex flex-wrap items-start gap-x-3 gap-y-3 px-4 py-3.5', style, className)}>
      {mark && <Mark kind={mark} className={cn('mt-[0.2rem] size-4.5', markStyle)} />}
      <div className="min-w-0 flex-1 basis-48">
        {title && <p className="font-[660]">{title}</p>}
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
    <Alert tone="error" className={className}>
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
        <div key={i} aria-hidden className={cn('h-20 border-b', i === 0 && 'running', className)} />
      ))}
    </div>
  );
}

/** As tall as the screen, so that the footer does not jump when the page arrives. */
export function PageLoading() {
  const { t } = useTranslation();
  return (
    <div role="status" className="sheet min-h-dvh pt-12">
      <span className="sr-only">{t('common.loading')}</span>
      <div aria-hidden className="running h-14 max-w-md border-b-2 border-print text-pen" />
      {Array.from({ length: 5 }, (_, i) => (
        <div key={i} aria-hidden className="h-16 border-b" />
      ))}
    </div>
  );
}
