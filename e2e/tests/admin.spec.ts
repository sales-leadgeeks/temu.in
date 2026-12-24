import { admin, Api, expect, settle, signIn, test, waitForMail } from './support';

test('an administrator suspends and restores an account, and both are recorded', async ({ page }) => {
  const { person, api } = await Api.register('Akun Nakal');
  await signIn(page, admin, '/admin/users');
  await page.getByLabel('Cari').fill(person.email);
  await page.getByLabel('Cari').press('Enter');
  await expect(page.getByRole('table')).toContainText(person.email);
  await page.getByRole('row', { name: new RegExp(person.email) }).getByRole('button', { name: 'Tangguhkan' }).click();
  await page.getByRole('dialog').getByLabel('Alasan untuk pengguna').fill('Laporan penipuan');
  await page.getByRole('dialog').getByRole('button', { name: 'Tangguhkan' }).click();
  await expect(page.getByRole('table')).toContainText('Laporan penipuan');
  await expect(api.call('GET', '/me')).rejects.toThrow(/401/);
  await waitForMail(person.email, /ditangguhkan/);
  await page.getByRole('button', { name: 'Pulihkan' }).click();
  await expect(page.getByRole('table')).toContainText('Aktif');
  await waitForMail(person.email, /aktif kembali/);

  const { user } = await (await new Api().signIn(person)).call<{ user: { id: number } }>('GET', '/me');
  await page.goto(`/admin/audit?q=user:${user.id}`);
  await expect(page.getByRole('table')).toContainText('user.suspend');
  await expect(page.getByRole('table')).toContainText('user.restore');
});

test('a refund that needs a transfer is settled by hand', async ({ page }) => {
  const shop = await Api.business('Transfer Manual');
  const { person, api } = await Api.register('Bayar Transfer');
  const booking = await api.book(shop.provider.id, shop.paid.id, 6);
  await settle(booking.payment!.order_id, 'settlement', 'bank_transfer');
  await api.call('POST', `/bookings/${booking.id}/cancel`, { reason: 'Batal' });

  await signIn(page, admin, '/admin');
  await page.getByRole('link', { name: 'Pengembalian dana manual' }).click();
  const row = page.getByRole('row', { name: new RegExp(person.email) });
  await row.getByRole('button', { name: 'Catat transfer' }).click();
  await expect(page.getByRole('dialog')).toContainText('Rp100.000');
  await page.getByLabel('Nomor referensi transfer').fill('BCA-20300107-1');
  await page.getByRole('dialog').getByRole('button', { name: 'Catat transfer' }).click();
  await expect(row).toBeHidden();
  const mail = await waitForMail(person.email, /Dana dikembalikan: Rp100\.000/);
  expect(mail.Text).toContain('BCA-20300107-1');
});

test('an administrator cancels a booking and the customer gets everything back', async ({ page }) => {
  const shop = await Api.business('Batal Admin');
  const { person, api } = await Api.register('Dibatalkan Admin');
  const booking = await api.book(shop.provider.id, shop.paid.id, 1);
  await settle(booking.payment!.order_id);
  await signIn(page, admin, `/admin/bookings?q=${booking.id}`);
  await page.getByRole('row', { name: new RegExp(person.email) }).getByRole('button', { name: 'Batalkan' }).click();
  await expect(page.getByRole('dialog')).toContainText('Rp100.000 kembali penuh');
  await page.getByRole('dialog').getByRole('textbox').fill('Usaha tutup mendadak');
  await page.getByRole('dialog').getByRole('button', { name: 'Ya, batalkan' }).click();
  await expect(page.getByRole('row', { name: new RegExp(person.email) })).toContainText('Dibatalkan');
  expect((await waitForMail(person.email, /Booking dibatalkan/)).Text).toContain('Usaha tutup mendadak');
  await waitForMail(person.email, /Dana dikembalikan/);
  await page.goto(`/admin/audit?q=booking:${booking.id}`);
  await expect(page.getByRole('table')).toContainText('/cancel');
});

test('categories can be added and switched off', async ({ page }) => {
  const slug = `uji-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`;
  await signIn(page, admin, '/admin/categories');
  await page.getByRole('button', { name: 'Kategori baru' }).click();
  await page.getByLabel('Nama Indonesia').fill(`Kategori ${slug}`);
  await page.getByLabel('Nama Inggris').fill(`Category ${slug}`);
  await page.getByLabel('Alamat').fill(slug);
  await page.getByLabel('Urutan').fill('900');
  await page.getByRole('button', { name: 'Simpan' }).click();
  await expect(page.getByRole('dialog')).toBeHidden();
  const categories = async () => (await new Api().call<{ categories: { slug: string }[] }>('GET', '/categories')).categories.map((c) => c.slug);
  expect(await categories()).toContain(slug);
  await page.getByRole('button', { name: `Ubah Kategori ${slug}` }).click();
  await page.getByLabel('Bisa dipilih').uncheck();
  await page.getByRole('button', { name: 'Simpan' }).click();
  await expect(page.getByRole('dialog')).toBeHidden();
  expect(await categories()).not.toContain(slug);
});
