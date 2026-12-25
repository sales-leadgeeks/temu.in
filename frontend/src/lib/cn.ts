import { clsx, type ClassValue } from 'clsx';
import { extendTailwindMerge } from 'tailwind-merge';

// Our own radius has to be known here, or `rounded-control rounded-2xl` keeps both
// and the order in the stylesheet decides.
const merge = extendTailwindMerge({ extend: { theme: { radius: ['control'] } } });

export function cn(...inputs: ClassValue[]) {
  return merge(clsx(inputs));
}
