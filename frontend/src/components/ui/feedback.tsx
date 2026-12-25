import { CircleAlert, CircleCheck, Info, LoaderCircle, TriangleAlert, type LucideIcon } from 'lucide-react';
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

const tones: Record<'info' | 'success' | 'warning' | 'error', { icon: LucideIcon; style: string }> = {
  info: { icon: Info, style: 'bg-brand-soft' },
  success: { icon: CircleCheck, style: 'bg-leaf-soft' },
  warning: { icon: TriangleAlert, style: 'bg-sun-soft text-sun-ink' },
  error: { icon: CircleAlert, style: 'bg-holiday-soft' }
};

interface AlertProps {
  tone?: keyof typeof tones;
  title?: ReactNode;
  children?: ReactNode;
  action?: ReactNode;
  className?: string;
}

export function Alert({ tone = 'info', title, children, action, className }: AlertProps) {
  const { icon: Icon, style } = tones[tone];
  return (
    <div role={tone === 'error' ? 'alert' : 'status'} className={cn('flex flex-wrap items-start gap-x-3 gap-y-3 rounded-xl p-4', style, className)}>
      <Icon className="mt-0.5 size-5 shrink-0" aria-hidden />
      <div className="min-w-0 flex-1 basis-48">
        {title && <p className="font-semibold">{title}</p>}
        {children && <div className="text-[0.95rem]">{children}</div>}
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

export function EmptyState({ title, children, action }: { title: ReactNode; children?: ReactNode; action?: ReactNode }) {
  return (
    <div className="grid justify-items-center gap-3 rounded-2xl border border-dashed border-line-strong px-6 py-12 text-center">
      <p className="text-lg font-bold">{title}</p>
      {children && <div className="max-w-md text-ink-soft">{children}</div>}
      {action}
    </div>
  );
}

export function Skeleton({ className }: { className?: string }) {
  return <div className={cn('animate-pulse rounded-lg bg-sunken', className)} aria-hidden />;
}

/** Placeholder rows with one announcement for screen readers. */
export function Loading({ rows = 3, className }: { rows?: number; className?: string }) {
  const { t } = useTranslation();
  return (
    <div role="status" className="grid gap-3">
      <span className="sr-only">{t('common.loading')}</span>
      {Array.from({ length: rows }, (_, i) => (
        <Skeleton key={i} className={cn('h-24', className)} />
      ))}
    </div>
  );
}

/** As tall as the screen, so that the footer does not jump when the page arrives. */
export function PageLoading() {
  const { t } = useTranslation();
  return (
    <div role="status" className="grid min-h-dvh content-start justify-items-center pt-[30vh] text-ink-soft">
      <LoaderCircle className="size-8 animate-spin" aria-hidden />
      <span className="sr-only">{t('common.loading')}</span>
    </div>
  );
}
