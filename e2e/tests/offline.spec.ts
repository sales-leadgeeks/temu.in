import { Api, expect, signIn, test } from './support';

test.use({ allowedErrors: [/ERR_INTERNET_DISCONNECTED/] });

test('without internet the next appointments are still there, until somebody signs out', async ({ page, context }) => {
  const shop = await Api.business('Tanpa Sinyal');
  const { person, api } = await Api.register('Di Kereta');
  await api.book(shop.provider.id, shop.free.id, 3);
  await signIn(page, person, '/bookings');
  await expect(page.getByText(shop.provider.name)).toBeVisible();
  await page.evaluate(() => navigator.serviceWorker.ready.then(() => undefined));
  await expect.poll(() => page.evaluate(async () => Boolean(await caches.match('/offline/bookings.json')))).toBe(true);

  await context.setOffline(true);
  await page.goto('/bookings');
  await expect(page.getByRole('heading', { name: 'Anda sedang offline' })).toBeVisible();
  await expect(page.getByRole('listitem')).toContainText(`Konsultasi, ${shop.provider.name}`);

  // The page notices the connection and opens the app by itself.
  await context.setOffline(false);
  await expect(page.getByRole('heading', { name: 'Anda sedang offline' })).toHaveCount(0, { timeout: 15_000 });
  await expect(page.getByText(shop.provider.name)).toBeVisible();
  await page.getByRole('button', { name: 'Menu' }).click();
  await page.getByRole('menuitem', { name: 'Keluar' }).click();
  await expect(page).toHaveURL('/');
  await context.setOffline(true);
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Anda sedang offline' })).toBeVisible();
  await expect(page.getByText(shop.provider.name)).toHaveCount(0);
  await context.setOffline(false);
});

test('the app can be installed', async ({ request, baseURL }) => {
  const response = await request.get(`${baseURL}/manifest.webmanifest`);
  expect(response.headers()['content-type']).toContain('application/manifest+json');
  const manifest = (await response.json()) as { icons: { src: string; sizes: string }[] };
  for (const icon of manifest.icons) {
    const file = await request.get(baseURL + icon.src);
    expect(file.headers()['content-type'], icon.src).toBe('image/png');
  }
});
