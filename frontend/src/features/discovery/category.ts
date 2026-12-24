import { api, type Schemas } from '@/api/client';
import { currentLanguage } from '@/lib/i18n';

export function categoryName(category: Pick<Schemas['Category'], 'name_id' | 'name_en'>): string {
  return currentLanguage() === 'en' ? category.name_en : category.name_id;
}

const rarelyChanges = { staleTime: 60 * 60_000 };

export function useCategories() {
  return api.useQuery('get', '/api/categories', {}, rarelyChanges).data?.categories ?? [];
}

export function useCities() {
  return api.useQuery('get', '/api/cities', {}, rarelyChanges).data?.cities ?? [];
}
