import { cva, type VariantProps } from 'class-variance-authority';
import { Slot } from 'radix-ui';
import type { ComponentProps } from 'react';
import { cn } from '@/lib/cn';

// Paper and ink. The surfaces of the front page bring their own shape and movement.
const flat = 'rounded-control transition-[background-color,border-color,color,transform] duration-(--t-tap) ease-arrive active:translate-y-px disabled:border-rule disabled:bg-tint disabled:text-soft';

export const buttonStyle = cva(
  [
    'inline-flex items-center justify-center gap-2 text-center font-bold select-none',
    'disabled:pointer-events-none aria-disabled:pointer-events-none',
    '[&_svg]:size-[1.1em] [&_svg]:shrink-0'
  ],
  {
    variants: {
      variant: {
        /** What a pen does: sign, book, pay. One per view. */
        primary: [flat, 'bg-pen text-on-pen hover:bg-pen-hover'],
        secondary: [flat, 'border-[1.5px] border-print text-print hover:bg-tint'],
        quiet: [flat, 'text-pen underline decoration-1 underline-offset-[0.25em] hover:decoration-2'],
        danger: [flat, 'bg-num text-on-num hover:opacity-90'],
        /** In a row of a list: red would shout from every line. It turns red when it is meant. */
        remove: [flat, 'text-soft underline decoration-1 underline-offset-[0.25em] hover:text-num hover:decoration-2'],
        dangerQuiet: [flat, 'text-num underline decoration-1 underline-offset-[0.25em] hover:decoration-2'],
        /** The front page: the one glossy button, and the quiet pill beside it. */
        gloss: 'ls-btn',
        pill: 'ls-card rounded-full text-ink transition-transform duration-(--t-state) motion-safe:hover:-translate-y-0.5 motion-safe:active:translate-y-0.5 motion-safe:active:scale-97'
      },
      size: {
        sm: 'min-h-9 px-3 type-small',
        md: 'min-h-11 px-5',
        lg: 'min-h-13 px-7 text-[1.0625rem]',
        icon: 'size-11'
      }
    },
    compoundVariants: [
      // Words, not boxes: they start where the text above them starts.
      { variant: ['quiet', 'remove', 'dangerQuiet'], size: ['sm', 'md', 'lg'], class: 'px-0 disabled:bg-transparent' },
      // In a line of text it does not make the line taller.
      { variant: ['quiet', 'remove', 'dangerQuiet'], size: 'sm', class: '-my-1.5' }
    ],
    defaultVariants: { variant: 'primary', size: 'md' }
  }
);

export type ButtonProps = ComponentProps<'button'> &
  VariantProps<typeof buttonStyle> & {
    /** Renders the child (a link) with the look of a button. */
    asChild?: boolean;
    /** Shows that it is being done and ignores clicks, without losing keyboard focus. */
    busy?: boolean;
  };

export function Button({ className, variant, size, asChild, busy, children, type = 'button', onClick, ...props }: ButtonProps) {
  const style = cn(buttonStyle({ variant, size }), busy && 'running', className);
  if (asChild) {
    return (
      <Slot.Root className={style} {...props}>
        {children}
      </Slot.Root>
    );
  }
  return (
    <button type={type} className={style} aria-disabled={busy || undefined} aria-busy={busy || undefined} onClick={busy ? (event) => event.preventDefault() : onClick} {...props}>
      {children}
    </button>
  );
}
