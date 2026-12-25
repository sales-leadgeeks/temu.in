import { X } from 'lucide-react';
import { Dialog as Radix } from 'radix-ui';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { Button, type ButtonProps } from './button';

interface DialogProps {
  open: boolean;
  onClose: () => void;
  title: ReactNode;
  description?: ReactNode;
  children?: ReactNode;
  footer?: ReactNode;
}

/** A second sheet: from the foot of a phone, or on top of the page. It leaves at once. */
export function Dialog({ open, onClose, title, description, children, footer }: DialogProps) {
  const { t } = useTranslation();
  return (
    <Radix.Root open={open} onOpenChange={(next) => !next && onClose()}>
      <Radix.Portal>
        <Radix.Overlay className="fixed inset-0 z-50 bg-shade transition-opacity duration-(--t-state) ease-arrive starting:opacity-0" />
        <Radix.Content
          {...(!description && { 'aria-describedby': undefined })}
          className={cn(
            'fixed inset-x-0 bottom-0 z-50 flex max-h-[92dvh] flex-col border-t-2 border-print bg-raised',
            'motion-safe:transition-[translate,opacity] motion-safe:duration-(--t-layout) motion-safe:ease-arrive motion-safe:starting:translate-y-full',
            'sm:inset-x-auto sm:top-1/2 sm:bottom-auto sm:left-1/2 sm:w-[min(36rem,calc(100vw-2rem))] sm:-translate-x-1/2 sm:-translate-y-1/2 sm:border-[1.5px]',
            'motion-safe:sm:starting:-translate-y-[calc(50%-1.5rem)] motion-safe:sm:starting:opacity-0'
          )}
        >
          <div className="flex items-start justify-between gap-4 border-b-3 border-double border-print px-5 py-4">
            <Radix.Title className="type-heading">{title}</Radix.Title>
            <Radix.Close className="-my-2 -mr-3 grid size-11 shrink-0 place-items-center text-print hover:bg-tint" aria-label={t('common.close')}>
              <X className="size-5" aria-hidden />
            </Radix.Close>
          </div>
          <div className="grid gap-5 overflow-y-auto p-5">
            {description && <Radix.Description className="text-soft">{description}</Radix.Description>}
            {children}
          </div>
          {footer && <div className="flex flex-col-reverse gap-x-6 gap-y-2 border-t px-5 py-4 pb-[max(1rem,env(safe-area-inset-bottom))] sm:flex-row sm:items-center sm:justify-end">{footer}</div>}
        </Radix.Content>
      </Radix.Portal>
    </Radix.Root>
  );
}

interface ConfirmProps extends Omit<DialogProps, 'footer'> {
  confirm: ReactNode;
  variant?: ButtonProps['variant'];
  busy?: boolean;
  disabled?: boolean;
  onConfirm: () => void;
}

export function ConfirmDialog({ confirm, variant = 'danger', busy, disabled, onConfirm, onClose, ...props }: ConfirmProps) {
  const { t } = useTranslation();
  return (
    <Dialog
      {...props}
      onClose={onClose}
      footer={
        <>
          <Button variant="quiet" onClick={onClose}>
            {t('common.back')}
          </Button>
          <Button variant={variant} busy={busy} disabled={disabled} onClick={onConfirm}>
            {confirm}
          </Button>
        </>
      }
    />
  );
}
