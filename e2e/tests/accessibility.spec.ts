import AxeBuilder from '@axe-core/playwright';
import type { Page } from '@playwright/test';
import { admin, Api, expect, pickTime, settle, signIn, test } from './support';

/** No serious problem, no horizontal scrolling, one main heading. */
async function check(page: Page, path: string) {
  await page.goto(path);
  await page.waitForLoadState('networkidle');
  await inspect(page, path);
}

async function inspect(page: Page, name: string) {
  await expect(page.getByRole('heading', { level: 1 }), name).toHaveCount(1);
  // Show the whole page at once: a button half behind the fixed bar at the bottom
  // of a phone would count as too small, although it scrolls into view.
  const size = page.viewportSize()!;
  await page.setViewportSize({ ...size, height: Math.max(size.height, await page.evaluate(() => document.documentElement.scrollHeight)) });
  const { violations } = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa']).analyze();
  expect(
    violations.filter((v) => v.impact === 'serious' || v.impact === 'critical').map((v) => `${name}: ${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`),
    name
  ).toEqual([]);
  await page.setViewportSize(size);
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(overflow, `${name} scrolls sideways`).toBeLessThanOrEqual(0);
}

for (const colorScheme of ['light', 'dark'] as const) {
  test.describe(colorScheme, () => {
    test.use({ colorScheme });

    test('public pages', async ({ page }) => {
      test.setTimeout(120_000);
      for (const path of ['/', '/search', '/search?q=tidakada', '/p/salon-melati', '/p/salon-melati/book', '/login', '/register', '/forgot-password', '/reset-password?token=x', '/verify-email', '/for-business', '/terms', '/privacy', '/refunds', '/tidak-ada']) {
        await check(page, path);
      }
    });

    test('customer pages', async ({ page }) => {
      test.setTimeout(120_000);
      const shop = await Api.business('Aksesibel');
      const { person, api } = await Api.register('Uji Akses');
      const pending = await api.book(shop.provider.id, shop.paid.id, 4);
      const paid = await api.book(shop.provider.id, shop.paid.id, 5);
      await settle(paid.payment!.order_id);
      await signIn(page, person);
      for (const path of ['/bookings', '/bookings?scope=past', `/bookings/${pending.id}`, `/bookings/${paid.id}`, `/bookings/${paid.id}/receipt`, '/favorites', '/notifications', '/account', '/dashboard/apply']) await check(page, path);
      await page.goto(`/bookings/${paid.id}`);
      await page.getByRole('button', { name: 'Pindah jadwal' }).click();
      await pickTime(page.getByRole('dialog'));
      // Show the whole page at once: a button half behind the fixed bar at the bottom
  // of a phone would count as too small, although it scrolls into view.
  const size = page.viewportSize()!;
  await page.setViewportSize({ ...size, height: Math.max(size.height, await page.evaluate(() => document.documentElement.scrollHeight)) });
  const { violations } = await new AxeBuilder({ page }).include('[role=dialog]').analyze();
      expect(violations.filter((v) => v.impact === 'serious' || v.impact === 'critical').map((v) => `${v.id}: ${v.nodes[0].html}`)).toEqual([]);
      await page.goto(`/p/${shop.provider.slug}/book?service=${shop.paid.id}`);
      await pickTime(page);
      await inspect(page, 'booking details');
      await page.getByRole('button', { name: 'Lanjut' }).click();
      await inspect(page, 'booking summary');
    });

    test('business pages', async ({ page }) => {
      test.setTimeout(120_000);
      await signIn(page, { email: 'sari@temu.test', password: admin.password }, '/dashboard');
      for (const path of ['', '/calendar?view=day', '/calendar?view=week', '/calendar?view=month', '/bookings', '/bookings/1', '/services', '/hours', '/customers', '/reviews', '/reports', '/profile']) await check(page, `/dashboard${path}`);
      await page.goto('/dashboard');
      await page.getByRole('button', { name: 'Catat janji temu' }).click();
      await page.getByRole('dialog').getByRole('button', { name: 'Simpan janji temu' }).click();
      // Show the whole page at once: a button half behind the fixed bar at the bottom
  // of a phone would count as too small, although it scrolls into view.
  const size = page.viewportSize()!;
  await page.setViewportSize({ ...size, height: Math.max(size.height, await page.evaluate(() => document.documentElement.scrollHeight)) });
  const { violations } = await new AxeBuilder({ page }).include('[role=dialog]').analyze();
      expect(violations.map((v) => v.id)).toEqual([]);
    });

    test('administration pages', async ({ page }) => {
      test.setTimeout(120_000);
      await signIn(page, admin, '/admin');
      for (const path of ['', '/providers', '/users', '/bookings', '/payments', '/refunds', '/reviews', '/notifications', '/categories', '/audit']) await check(page, `/admin${path}`);
      await page.goto('/admin/providers?q=gunawan');
      await page.getByRole('link', { name: 'Barbershop Gunawan' }).click();
      await expect(page.getByRole('heading', { name: 'Pemilik' })).toBeVisible();
      await inspect(page, 'provider');
    });
  });
}

test('a booking can be made with the keyboard alone', async ({ page, isMobile }) => {
  test.skip(isMobile, 'phones have no Tab key');
  const shop = await Api.business('Papan Ketik');
  const { person } = await Api.register('Tanpa Tetikus');
  await signIn(page, person, `/p/${shop.provider.slug}/book`);
  /** Presses Tab until the wanted element has the focus, as a keyboard user does. */
  const tabTo = async (what: ReturnType<Page['locator']>) => {
    await expect(what).toBeVisible();
    for (let i = 0; i < 80; i++) {
      if (await what.evaluate((el) => el === document.activeElement)) return;
      await page.keyboard.press('Tab');
    }
    throw new Error(`Tab never reaches ${what}`);
  };
  await page.reload(); // signing in has moved the focus into the page
  await expect(page.getByRole('button', { name: /^Konsultasi/ })).toBeVisible();
  await page.keyboard.press('Tab');
  await expect(page.getByRole('link', { name: 'Langsung ke isi' })).toBeFocused();
  await page.keyboard.press('Enter');
  await tabTo(page.getByRole('button', { name: /^Konsultasi/ }));
  await page.keyboard.press('Enter');
  await expect(page.getByRole('heading', { name: 'Waktu' })).toBeFocused();
  // The arrow keys move between days, Enter takes one.
  const grid = page.getByRole('grid');
  await expect(grid.getByRole('button', { disabled: false }).first()).toBeVisible();
  for (let i = 0; i < 80 && !(await grid.evaluate((g) => g.contains(document.activeElement))); i++) await page.keyboard.press('Tab');
  await page.keyboard.press('ArrowRight');
  await page.keyboard.press('Enter');
  const slots = page.locator('input[name="slot"]');
  await expect(slots.first()).toBeAttached();
  for (let i = 0; i < 20 && !(await slots.first().evaluate((el) => el.closest('div')!.contains(document.activeElement))); i++) await page.keyboard.press('Tab');
  await page.keyboard.press('Space');
  await expect(page.getByRole('heading', { name: 'Data Anda' })).toBeFocused();
  await tabTo(page.getByRole('button', { name: 'Lanjut' }));
  await page.keyboard.press('Enter');
  await tabTo(page.getByRole('button', { name: 'Konfirmasi booking' }));
  await page.keyboard.press('Enter');
  await expect(page.getByText('Booking Anda terkonfirmasi')).toBeVisible();
});
