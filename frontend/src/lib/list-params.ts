import { useSearchParams } from 'react-router';

/** Filters and the page number of a list, kept in the address. */
export function useListParams<K extends string>(...names: K[]) {
  const [params, setParams] = useSearchParams();
  const values = Object.fromEntries(names.map((n) => [n, params.get(n) || undefined])) as Record<K, string | undefined>;
  return {
    values,
    page: Number(params.get('page')) || 1,
    set: (changes: Partial<Record<K | 'page', string>>) =>
      setParams((previous) => {
        const next = new URLSearchParams(previous);
        if (!('page' in changes)) next.delete('page');
        for (const [k, v] of Object.entries(changes) as [string, string][]) {
          if (v) next.set(k, v);
          else next.delete(k);
        }
        return next;
      })
  };
}
