import { X } from 'lucide-react';
import { Dialog as Radix } from 'radix-ui';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Button, type ButtonProps } from './button';

interface DialogProps {
  open: boolean;
  onClose: () => void;
  title: ReactNode;
  description?: ReactNode;
  children?: ReactNode;
  footer?: ReactNode;
}

/** A sheet from the bottom on phones, a centred window on larger screens. */
export function Dialog({ open, onClose, title, description, children, footer }: DialogProps) {
  const { t } = useTranslation();
  return (
    <Radix.Root open={open} onOpenChange={(next) => !next && onClose()}>
      <Radix.Portal>
        <Radix.Overlay className="fixed inset-0 z-50 bg-black/55 data-[state=open]:animate-in data-[state=open]:fade-in" />
        <Radix.Content
          {...(!description && { 'aria-describedby': undefined })}
          className="fixed inset-x-0 bottom-0 z-50 flex max-h-[92dvh] flex-col rounded-t-2xl bg-surface shadow-xl data-[state=open]:animate-in data-[state=open]:slide-in-from-bottom-6 sm:inset-x-auto sm:top-1/2 sm:bottom-auto sm:left-1/2 sm:w-[min(34rem,calc(100vw-2rem))] sm:-translate-x-1/2 sm:-translate-y-1/2 sm:rounded-2xl"
        >
          <div className="flex items-start justify-between gap-4 px-5 pt-5">
            <Radix.Title className="text-xl font-bold">{title}</Radix.Title>
            <Radix.Close className="-mt-1.5 -mr-2 grid size-10 place-items-center rounded-lg text-ink-soft hover:bg-sunken" aria-label={t('common.close')}>
              <X className="size-5" aria-hidden />
            </Radix.Close>
          </div>
          <div className="grid gap-4 overflow-y-auto px-5 pt-2 pb-5">
            {description && <Radix.Description className="text-ink-soft">{description}</Radix.Description>}
            {children}
          </div>
          {footer && <div className="flex flex-col-reverse gap-2 border-t px-5 py-4 sm:flex-row sm:justify-end">{footer}</div>}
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
          <Button variant="secondary" onClick={onClose}>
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
