import { cva, type VariantProps } from 'class-variance-authority';
import { Slot } from 'radix-ui';
import type { ComponentProps } from 'react';
import { cn } from '@/lib/cn';

export const buttonStyle = cva(
  [
    'inline-flex items-center justify-center gap-2 rounded-control text-center font-bold select-none',
    'transition-[background-color,border-color,color,transform] duration-(--t-tap) ease-arrive active:translate-y-px',
    'disabled:pointer-events-none disabled:border-rule disabled:bg-tint disabled:text-soft aria-disabled:pointer-events-none',
    '[&_svg]:size-[1.1em] [&_svg]:shrink-0'
  ],
  {
    variants: {
      variant: {
        /** What a pen does: sign, book, pay. One per view. */
        primary: 'bg-pen text-on-pen hover:bg-pen-hover',
        secondary: 'border-[1.5px] border-print text-print hover:bg-tint',
        quiet: 'text-pen underline decoration-1 underline-offset-[0.25em] hover:decoration-2',
        danger: 'bg-num text-on-num hover:opacity-90',
        /** In a row of a list: red would shout from every line. It turns red when it is meant. */
        remove: 'text-soft underline decoration-1 underline-offset-[0.25em] hover:text-num hover:decoration-2',
        dangerQuiet: 'text-num underline decoration-1 underline-offset-[0.25em] hover:decoration-2'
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
