import { createServer } from 'node:http';
import type { AddressInfo } from 'node:net';
import { Api, baseURL, expect, signIn, test } from './support';

/** A website of its own origin. Browsers do not let public sites frame a local address, so it is local too. */
async function website(html: string) {
  const server = createServer((_, res) => res.setHeader('Content-Type', 'text/html').end(html));
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  return { address: `http://127.0.0.1:${(server.address() as AddressInfo).port}/`, close: () => server.close() };
}

test.use({ allowedErrors: [/frame-ancestors|X-Frame-Options|ERR_BLOCKED_BY_RESPONSE/] });

test('the booking widget works inside another website', async ({ page, context }) => {
  const shop = await Api.business('Widget Toko');
  await signIn(page, shop.owner, '/dashboard/profile');
  const code = await page.getByLabel('Kode widget').inputValue();
  expect(code).toContain(`/embed/${shop.provider.slug}`);

  // Another website shows it, and tries to show other pages too.
  const site = await website(`<h1>Toko</h1>${code}<iframe name="private" src="${baseURL}/bookings"></iframe>`);
  await page.goto(site.address);
  const widget = page.frameLocator('iframe').first();
  await widget.getByRole('button', { name: /Konsultasi/ }).click();
  await widget.locator('[data-day] button:enabled').first().click();
  await widget.getByRole('radio').first().check({ force: true });
  const [tab] = await Promise.all([context.waitForEvent('page'), widget.getByRole('link', { name: /^Lanjutkan booking/ }).click()]);
  await expect(tab).toHaveURL(new RegExp(`/p/${shop.provider.slug}/book\\?service=${shop.free.id}&date=.*&time=`));
  await expect(tab.getByRole('heading', { name: 'Data Anda' })).toBeVisible();
  await expect(page.frame('private')!.getByRole('heading')).toHaveCount(0);
  site.close();
});

test('only the widget may be shown in a frame', async ({ request }) => {
  for (const [path, framed] of [['/', false], ['/bookings', false], ['/login', false], ['/embed/salon-melati', true], ['/embed/../bookings', false], ['/embed/salon-melati/bookings', false], ['/embed/x/login', false]] as const) {
    const headers = (await request.get(baseURL + path)).headers();
    expect(headers['content-security-policy'].includes('frame-ancestors *'), path).toBe(framed);
    expect(headers['x-frame-options'], path).toBe(framed ? undefined : 'DENY');
  }
});
