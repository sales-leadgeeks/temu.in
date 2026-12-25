import { type ComponentType, lazy } from 'react';

/**
 * A part of a page that is loaded by itself because the page is complete
 * without it. When its code does not arrive, it is left out; the rest stays.
 */
export function optional<P extends object>(load: () => Promise<ComponentType<P>>) {
  return lazy(async () => ({ default: await load().catch((): ComponentType<P> => () => null) }));
}
