import { Api, expect, linkIn, signIn, test, waitForMail } from './support';

test('a cancelled time goes to the customer who waits for it', async ({ page }) => {
  const shop = await Api.business('Selalu Penuh');
  // One appointment a day.
  const { staff } = await shop.api.call<{ staff: { id: string }[] }>('GET', `/providers/${shop.provider.id}/staff`);
  await shop.api.call('PUT', `/providers/${shop.provider.id}/staff/${staff[0].id}/hours`, { hours: [0, 1, 2, 3, 4, 5, 6].map((day_of_week) => ({ day_of_week, start_time: '10:00', end_time: '10:30' })) });
  const lucky = await Api.register('Lebih Dulu');
  const booking = await lucky.api.book(shop.provider.id, shop.free.id, 5);
  const { booking: taken } = await lucky.api.call<{ booking: { booking_date: string } }>('GET', `/bookings/${booking.id}`);

  const { person } = await Api.register('Sabar Menunggu');
  await signIn(page, person, `/p/${shop.provider.slug}/book?service=${shop.free.id}`);
  await page.getByRole('button', { name: 'Masuk daftar tunggu' }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('Tanggal').fill(taken.booking_date);
  await dialog.getByLabel('Waktu yang cocok').selectOption('Pagi, sebelum 12.00');
  await dialog.getByRole('button', { name: 'Kabari saya' }).click();
  await expect(page.getByText('Anda masuk daftar tunggu')).toBeVisible();
  await page.goto('/bookings?scope=waitlist');
  await expect(page.getByText('Menunggu', { exact: true })).toBeVisible();

  const owner = await page.context().browser()!.newContext();
  const desk = await owner.newPage();
  await signIn(desk, shop.owner, '/dashboard/bookings');
  await expect(desk.getByRole('heading', { name: 'Daftar tunggu' })).toBeVisible();
  await expect(desk.getByText('Sabar Menunggu')).toBeVisible();
  await owner.close();

  await lucky.api.call('POST', `/bookings/${booking.id}/cancel`, { reason: 'Sakit' });
  const mail = await waitForMail(person.email, /Ada waktu kosong untuk Anda/);
  expect(mail.Text).toContain('Kami menahan waktu ini sampai');
  await page.goto(linkIn(mail));
  await expect(page.getByText(/Waktu ini ditahan untuk Anda sampai/)).toBeVisible();
  await page.getByRole('button', { name: 'Ambil waktu ini' }).click();
  await expect(page.getByText('Terkonfirmasi')).toBeVisible();
  await waitForMail(person.email, /Booking dikonfirmasi/);
  await page.goto('/bookings?scope=waitlist');
  await expect(page.getByText('Sudah dapat waktu')).toBeVisible();
});
