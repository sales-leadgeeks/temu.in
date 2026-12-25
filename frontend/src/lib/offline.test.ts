import { afterEach, expect, it, vi } from 'vitest';
import { booking } from '@/test/data';
import { forgetOffline, saveForOffline } from './offline';

afterEach(() => vi.unstubAllGlobals());

it('leaves nothing behind when somebody signs out while a copy is being written', async () => {
  const stored = new Map<string, string>();
  const slowly = () => new Promise((resolve) => setTimeout(resolve, 20));
  vi.stubGlobal('caches', {
    open: async () => {
      await slowly();
      return { put: async (key: string, response: Response) => void stored.set(key, await response.text()) };
    },
    delete: () => Promise.resolve(stored.clear())
  });
  void saveForOffline([booking({ provider_name: 'Salon Melati' })]);
  await forgetOffline();
  expect(stored.size).toBe(0);

  await saveForOffline([booking({ provider_name: 'Salon Melati' }), booking({ is_offer: true, provider_name: 'Tawaran' })]);
  const [copy] = stored.values();
  expect(copy).toContain('Salon Melati');
  // Offers are not appointments, and nothing private beyond the list is kept.
  expect(copy).not.toContain('Tawaran');
  expect(copy).not.toMatch(/customer|phone|notes|price/);
});
