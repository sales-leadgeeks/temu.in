import { Api, expect, signIn, test, waitForMail } from './support';

test('appointments reach a calendar app by email and by a private address', async ({ page, request, browser, extraHTTPHeaders }) => {
  const shop = await Api.business('Kalender Rapi');
  const { person, api } = await Api.register('Suka Teratur');
  const booking = await api.book(shop.provider.id, shop.free.id, 3);
  const mail = await waitForMail(person.email, /Booking dikonfirmasi/);
  expect(mail.Attachments.map((a) => a.FileName)).toEqual(['janji-temu.ics']);

  await signIn(page, person, '/account');
  const card = page.locator('section', { has: page.getByRole('heading', { name: 'Kalender Anda' }) }).first();
  await card.getByRole('button', { name: 'Buat alamat kalender' }).click();
  const url = await card.getByLabel('Alamat rahasia').inputValue();
  const feed = await request.get(url);
  expect(feed.headers()['content-type']).toContain('text/calendar');
  expect(await feed.text()).toContain(`UID:booking-${booking.id}@temu.in`);

  await card.getByRole('button', { name: 'Cabut alamat' }).click();
  await expect(card.getByRole('button', { name: 'Buat alamat kalender' })).toBeVisible();
  expect((await request.get(url)).status()).toBe(404);

  const office = await browser.newContext({ extraHTTPHeaders });
  const desk = await office.newPage();
  await signIn(desk, shop.owner, '/account');
  await expect(desk.getByRole('heading', { name: 'Janji temu di usaha saya' })).toBeVisible();
  await office.close();
});
