import { type Page } from '@playwright/test';
import { admin, Api, expect, moveIntoPast, signIn, test, waitForMail } from './support';

// What a stranger can write anywhere: a tag that runs, one that ends a script or
// an attribute, and a placeholder of a template engine.
const hostile = `"><img src=x onerror="window.hacked=1"></script><script>window.hacked=1</script>{{7*7}}`;

async function harmless(page: Page, path: string, shown = true) {
  await page.goto(path);
  await expect(page.getByRole('main')).toBeVisible();
  // It has to show as text, so the page really contained it.
  if (shown) await expect(page.getByText('onerror=').filter({ visible: true }).first(), path).toBeVisible();
  const found = await page.evaluate(() => ({ ran: 'hacked' in window, tag: document.querySelector('img[src="x"]') !== null, title: document.title }));
  expect(found, path).toMatchObject({ ran: false, tag: false });
}

test('text from strangers never becomes part of a page', async ({ page, browser }, info) => {
  test.slow();
  const shop = await Api.business(`Jahat ${hostile}`);
  const base = `/providers/${shop.provider.id}`;
  const { service } = await shop.api.call<{ service: { id: string } }>('POST', `${base}/services`, { name: `Layanan ${hostile}`, description: hostile, duration: 30, price: 0 });
  const { staff } = await shop.api.call<{ staff: { id: string }[] }>('GET', `${base}/staff`);
  const person1 = `Orang "><img src=x onerror=alert(1)>`;
  await shop.api.call('PUT', `${base}/staff/${staff[0].id}`, { name: person1, service_ids: [service.id], is_active: true });
  await shop.api.call('POST', `${base}/staff`, { name: `Dua ${person1}`, service_ids: [service.id] });
  const { person, api } = await Api.register('Penyusup');
  await api.call('PUT', '/me', { name: hostile, phone: '', locale: 'id', email_reminders: true, email_review_requests: true });
  const slot = await api.freeSlot(shop.provider.id, service.id, 2);
  const { booking } = await api.call<{ booking: { id: number } }>('POST', '/bookings', { provider_id: shop.provider.id, service_id: service.id, customer_name: hostile, customer_notes: hostile, slot });

  await harmless(page, `/p/${shop.provider.slug}`);
  await harmless(page, `/p/${shop.provider.slug}/book?service=${service.id}`);
  await harmless(page, `/search?q=${encodeURIComponent('Jahat "><img src=x onerror=')}`);
  await harmless(page, `/login?next=${encodeURIComponent(`/search?q=${hostile}`)}`, false);

  await signIn(page, person, '/bookings');
  await harmless(page, '/bookings');
  await harmless(page, `/bookings/${booking.id}`);
  await harmless(page, `/bookings/${booking.id}/receipt`, false); // a free booking has none
  await harmless(page, '/notifications');
  await moveIntoPast(booking.id);
  await shop.api.call('POST', `/bookings/${booking.id}/complete`);
  await api.call('POST', `/bookings/${booking.id}/review`, { rating: 1, comment: hostile });
  await harmless(page, `/p/${shop.provider.slug}`);

  const { baseURL, viewport } = info.project.use;
  for (const [who, paths] of [
    [shop.owner, ['/dashboard', '/dashboard/bookings', '/dashboard/services', '/dashboard/team', '/dashboard/customers', '/dashboard/reviews', '/dashboard/profile', '/dashboard/reports']],
    [admin, [`/admin/providers/${shop.provider.id}`, '/admin/providers?q=Jahat', '/admin/bookings?q=onerror', '/admin/users?q=onerror', '/admin/reviews', '/admin/audit?q=Jahat']]
  ] as const) {
    const context = await browser.newContext({ baseURL, viewport });
    const desk = await context.newPage();
    await signIn(desk, who);
    // The profile shows it inside form fields, reports only in a table by service.
    for (const path of paths) await harmless(desk, path, !/dashboard$|profile|reports/.test(path));
    await context.close();
  }

  const mail = await waitForMail(shop.owner.email, /Booking baru/);
  expect(mail.HTML).toContain('&lt;img src=x');
  expect(mail.HTML).not.toContain('<img src=x');
});
