import { useSyncExternalStore } from 'react';

export type Theme = 'light' | 'dark' | 'system';
const storageKey = 'temu.theme';
const listeners = new Set<() => void>();
const systemDark = () => window.matchMedia?.('(prefers-color-scheme: dark)');

function current(): Theme {
  try {
    const stored = localStorage.getItem(storageKey);
    return stored === 'light' || stored === 'dark' ? stored : 'system';
  } catch {
    return 'system';
  }
}

function apply() {
  const theme = current();
  document.documentElement.classList.toggle('dark', theme === 'dark' || (theme === 'system' && Boolean(systemDark()?.matches)));
}

systemDark()?.addEventListener('change', apply);

export function setTheme(theme: Theme) {
  try {
    if (theme === 'system') localStorage.removeItem(storageKey);
    else localStorage.setItem(storageKey, theme);
  } catch {
    document.documentElement.classList.toggle('dark', theme === 'dark');
    return;
  }
  apply();
  listeners.forEach((notify) => notify());
}

export function useTheme(): Theme {
  return useSyncExternalStore((notify) => {
    listeners.add(notify);
    return () => listeners.delete(notify);
  }, current);
}
