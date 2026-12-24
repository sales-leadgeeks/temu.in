import i18next from 'i18next';
import { initReactI18next } from 'react-i18next';
import type id from '@/locales/id.json';

export type Language = 'id' | 'en';
const storageKey = 'temu.lang';

declare module 'i18next' {
  interface CustomTypeOptions {
    defaultNS: 'app';
    resources: { app: typeof id };
  }
}

const load: Record<Language, () => Promise<{ default: object }>> = {
  id: () => import('@/locales/id.json'),
  en: () => import('@/locales/en.json')
};

function stored(): Language {
  try {
    return localStorage.getItem(storageKey) === 'en' ? 'en' : 'id';
  } catch {
    return 'id';
  }
}

/** Loads the visitor's language only, before the first render. */
export async function initI18n(language: Language = stored()) {
  await i18next.use(initReactI18next).init({
    lng: language,
    fallbackLng: false,
    ns: ['app'],
    defaultNS: 'app',
    resources: { [language]: { app: (await load[language]()).default } },
    interpolation: { escapeValue: false } // React escapes
  });
  document.documentElement.lang = language;
}

export function currentLanguage(): Language {
  return i18next.language === 'en' ? 'en' : 'id';
}

export async function changeLanguage(language: Language) {
  if (!i18next.hasResourceBundle(language, 'app')) i18next.addResourceBundle(language, 'app', (await load[language]()).default);
  await i18next.changeLanguage(language);
  document.documentElement.lang = language;
  try {
    localStorage.setItem(storageKey, language);
  } catch {
    // Storage is blocked: the choice lasts until the page closes.
  }
}
