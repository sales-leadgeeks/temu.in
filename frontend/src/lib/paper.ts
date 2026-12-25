import { useLayoutEffect } from 'react';
import type { Copy } from '@/components/nota';

/**
 * Whose copy of the form the page is: white for customers, pink for the
 * business, yellow for the archive. It is set on <html>, so that dialogs and
 * menus have the same paper. theme.js does the same before the first paint.
 */
export function usePaper(copy: Copy) {
  useLayoutEffect(() => {
    document.documentElement.dataset.copy = copy;
  }, [copy]);
}
