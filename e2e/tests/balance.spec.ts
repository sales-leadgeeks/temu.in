import { admin, Api, expect, moveIntoPast, payOnMidtrans, signIn, test, waitForMail } from './support';

test('money of a booking reaches the balance and is paid out', async ({ page, browser, extraHTTPHeaders }) => {
  const shop = await Api.business('Saldo Pertama');
  const { person, api } = await Api.register('Bayar Lunas');
  const booking = await api.book(shop.provider.id, shop.paid.id, 3);
  await signIn(page, person, `/bookings/${booking.id}`);
  await page.getByRole('button', { name: /^Bayar/ }).click();
  await payOnMidtrans(page, 'QRIS');
  await expect(page.getByText('Booking Anda terkonfirmasi')).toBeVisible({ timeout: 20_000 });
  await moveIntoPast(booking.id);

  // The business closes the booking, so the money can no longer go back.
  await shop.api.call('POST', `/bookings/${booking.id}/complete`);

  const shopWindow = await browser.newContext({ extraHTTPHeaders });
  const desk = await shopWindow.newPage();
  await signIn(desk, shop.owner, '/dashboard/balance');
  await expect(desk.getByText('Rp100.000').first()).toBeVisible();
  await expect(desk.getByText('Belum ada rekening')).toBeVisible();
  await desk.getByRole('button', { name: 'Isi rekening' }).click();
  const dialog = desk.getByRole('dialog');
  await dialog.getByLabel('Bank').fill('BCA');
  await dialog.getByLabel('Nama pemilik rekening').fill('Saldo Pertama');
  await dialog.getByLabel('Nomor rekening').fill('123-456-7890');
  await dialog.getByLabel('Kata sandi saat ini').fill(shop.owner.password);
  await dialog.getByRole('button', { name: 'Simpan' }).click();
  await expect(desk.getByText('BCA •••• 7890')).toBeVisible();
  await waitForMail(shop.owner.email, /Rekening pencairan diubah/);

  const office = await browser.newContext({ extraHTTPHeaders });
  const boss = await office.newPage();
  await signIn(boss, admin, '/admin/payouts');
  await boss.getByRole('searchbox').fill(shop.provider.name);
  await boss.getByRole('searchbox').press('Enter');
  await boss.getByRole('button', { name: `Buat pencairan ${shop.provider.name}` }).click();
  await expect(boss.getByLabel('Jumlah (Rp)')).toHaveValue('100000');
  await boss.getByRole('dialog').getByRole('button', { name: 'Buat pencairan' }).click();
  const row = boss.getByRole('table', { name: 'Daftar pencairan' }).locator('tr, li', { hasText: shop.provider.name });
  await expect(row).toContainText('BCA 1234567890');
  await row.getByRole('button', { name: 'Catat transfer' }).click();
  await boss.getByRole('dialog').getByLabel('Nomor referensi').fill('TRX-778');
  await boss.getByRole('dialog').getByRole('button', { name: 'Catat transfer' }).click();
  await expect(row).toContainText('TRX-778');
  await expect(row).not.toContainText('1234567890');
  await office.close();

  await waitForMail(shop.owner.email, /Saldo dicairkan: Rp100\.000/);
  await desk.reload();
  await expect(desk.getByText('Sudah ditransfer')).toBeVisible();
  await expect(desk.getByText('-Rp100.000')).toBeVisible();
  await shopWindow.close();
});
