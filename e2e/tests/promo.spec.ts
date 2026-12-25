import { Api, expect, payOnMidtrans, signIn, test, waitForMail } from './support';

test('a business makes a code and a customer pays less with it', async ({ page, browser, extraHTTPHeaders }) => {
  const shop = await Api.business('Promo Akhir Tahun');
  const office = await browser.newContext({ extraHTTPHeaders });
  const desk = await office.newPage();
  await signIn(desk, shop.owner, '/dashboard/promo-codes');
  await desk.getByRole('button', { name: 'Buat kode promo' }).first().click();
  await desk.getByRole('textbox', { name: 'Kode promo' }).fill('hemat 20');
  await desk.getByLabel('Diskon (%)').fill('20');
  await desk.getByLabel('Batas total').fill('1');
  await desk.getByRole('dialog').getByRole('button', { name: 'Simpan' }).click();
  await expect(desk.getByRole('button', { name: 'Ubah HEMAT20' })).toBeVisible();

  const { person, api } = await Api.register('Suka Diskon');
  const slot = await api.freeSlot(shop.provider.id, shop.paid.id, 3);
  await signIn(page, person, `/p/${shop.provider.slug}/book?service=${shop.paid.id}&date=${slot.date}&time=${slot.start_time}-${slot.end_time}`);
  await page.getByRole('button', { name: 'Periksa booking' }).click();
  await page.getByRole('button', { name: 'Punya kode promo?' }).click();
  await page.getByRole('textbox', { name: 'Kode promo' }).fill('Hemat20');
  await page.getByRole('button', { name: 'Pakai' }).click();
  await expect(page.getByText('hemat Rp20.000')).toBeVisible();
  await page.getByRole('button', { name: 'Booking dan bayar Rp80.000' }).click();
  await payOnMidtrans(page, 'QRIS');
  await expect(page.getByText('Booking Anda terkonfirmasi')).toBeVisible({ timeout: 20_000 });
  await expect(page.getByText('HEMAT20')).toBeVisible();
  await waitForMail(person.email, /Bukti pembayaran Rp80\.000/);

  await desk.reload();
  await expect(desk.getByRole('table')).toContainText('1 / 1');
  await office.close();
});
