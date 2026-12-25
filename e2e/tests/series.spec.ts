import { Api, expect, signIn, test, waitForMail } from './support';

test('an appointment repeats every week, and the rest of it can be cancelled', async ({ page, browser, extraHTTPHeaders }) => {
  const shop = await Api.business('Les Mingguan');
  const office = await browser.newContext({ extraHTTPHeaders });
  const desk = await office.newPage();
  await signIn(desk, shop.owner, '/dashboard/profile');
  await desk.getByRole('switch', { name: 'Terima booking berulang' }).click();
  await desk.getByRole('button', { name: 'Simpan', exact: true }).last().click();
  await expect(desk.getByText('Tersimpan').last()).toBeVisible();
  await office.close();

  // The second week is taken already.
  const { person, api } = await Api.register('Murid Tetap');
  const first = await api.freeSlot(shop.provider.id, shop.free.id, 3);
  const week = (n: number) => new Date(Date.parse(first.date) + n * 7 * 86_400_000).toISOString().slice(0, 10);
  const rival = await Api.register('Sudah Ada');
  await rival.api.call('POST', '/bookings', { provider_id: shop.provider.id, service_id: shop.free.id, customer_name: 'x', slot: { ...first, date: week(1) } });

  await signIn(page, person, `/p/${shop.provider.slug}/book?service=${shop.free.id}&date=${first.date}&time=${first.start_time}-${first.end_time}`);
  await page.getByRole('button', { name: 'Periksa booking' }).click();
  await page.getByLabel('Ulangi booking ini').selectOption('Setiap minggu');
  await expect(page.getByText('sudah penuh')).toHaveCount(1);
  await page.getByRole('button', { name: 'Booking 3 janji temu' }).click();
  await expect(page.getByText('Booking Anda terkonfirmasi')).toBeVisible();
  const series = page.getByRole('main').locator('section', { hasText: 'Janji temu yang berulang' });
  await expect(series.getByRole('listitem')).toHaveCount(3);
  const mail = await waitForMail(person.email, /Booking dikonfirmasi/);
  expect(mail.Text).toContain('Juga pada');

  await series.getByRole('link').first().click();
  await page.getByRole('button', { name: 'Batalkan booking' }).click();
  await page.getByRole('dialog').getByText('Ini dan semua yang berikutnya (2)').click();
  await page.getByRole('dialog').getByRole('button', { name: 'Ya, batalkan' }).click();
  await expect(series.getByText('Dibatalkan')).toHaveCount(2);
  await expect(series.getByText('Terkonfirmasi')).toHaveCount(1);
});

test('a whole series moves one week, into its own dates', async ({ page }) => {
  const shop = await Api.business('Terapi Rutin');
  const { rules } = shop.provider;
  await shop.api.call('PUT', `/providers/${shop.provider.id}/rules`, { ...rules, allow_series: true });
  const { person, api } = await Api.register('Pindah Minggu');
  const first = await api.freeSlot(shop.provider.id, shop.free.id, 3);
  const week = (n: number) => new Date(Date.parse(first.date) + n * 7 * 86_400_000).toISOString().slice(0, 10);
  const { booking } = await api.call<{ booking: { id: number } }>('POST', '/bookings', {
    provider_id: shop.provider.id,
    service_id: shop.free.id,
    customer_name: person.name,
    slot: first,
    repeat: { every_weeks: 1, dates: [week(1)] }
  });
  await signIn(page, person, `/bookings/${booking.id}`);
  await page.getByRole('button', { name: 'Pindah jadwal' }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByText('Ini dan semua yang berikutnya (2)').click();
  if (week(1).slice(0, 7) !== new Date().toISOString().slice(0, 7)) await dialog.getByRole('button', { name: 'Bulan berikutnya' }).click();
  await dialog.locator(`[data-day="${week(1)}"] button`).click();
  await dialog.getByText(first.start_time, { exact: true }).click();
  await dialog.getByRole('button', { name: /^Pindah ke/ }).click();
  await expect(dialog).toBeHidden();
  const { bookings } = await api.call<{ bookings: { booking_date: string }[] }>('GET', `/bookings/${booking.id}/series`);
  expect(bookings.map((b) => b.booking_date)).toEqual([week(1), week(2)]);
});
