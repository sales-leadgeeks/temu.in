import { cva, type VariantProps } from 'class-variance-authority';
import { LoaderCircle } from 'lucide-react';
import { Slot } from 'radix-ui';
import type { ComponentProps } from 'react';
import { cn } from '@/lib/cn';

export const buttonStyle = cva(
  'inline-flex items-center justify-center gap-2 rounded-lg font-semibold text-center transition-colors disabled:opacity-55 aria-disabled:opacity-55 aria-disabled:pointer-events-none [&_svg]:size-[1.15em] [&_svg]:shrink-0',
  {
    variants: {
      variant: {
        primary: 'bg-brand text-on-brand hover:bg-brand-hover',
        secondary: 'border border-line-strong bg-surface text-ink hover:border-brand hover:text-brand',
        quiet: 'text-brand hover:bg-brand-soft',
        danger: 'bg-holiday text-on-holiday hover:bg-holiday-hover',
        dangerQuiet: 'text-holiday hover:bg-holiday-soft'
      },
      size: {
        sm: 'min-h-9 px-3 py-1.5 text-sm',
        md: 'min-h-11 px-4 py-2 text-[0.95rem]',
        lg: 'min-h-13 px-6 py-3 text-base',
        icon: 'size-11'
      }
    },
    defaultVariants: { variant: 'primary', size: 'md' }
  }
);

export type ButtonProps = ComponentProps<'button'> &
  VariantProps<typeof buttonStyle> & {
    /** Renders the child (a link) with the look of a button. */
    asChild?: boolean;
    /** Shows a spinner and ignores clicks, without losing keyboard focus. */
    busy?: boolean;
  };

export function Button({ className, variant, size, asChild, busy, children, type = 'button', onClick, ...props }: ButtonProps) {
  const style = cn(buttonStyle({ variant, size }), className);
  if (asChild) {
    return (
      <Slot.Root className={style} {...props}>
        {children}
      </Slot.Root>
    );
  }
  return (
    <button
      type={type}
      className={style}
      aria-disabled={busy || undefined}
      aria-busy={busy || undefined}
      onClick={busy ? (event) => event.preventDefault() : onClick}
      {...props}
    >
      {busy && <LoaderCircle className="animate-spin" aria-hidden />}
      {children}
    </button>
  );
}
