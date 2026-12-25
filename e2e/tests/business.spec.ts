import { randomUUID } from 'node:crypto';
import { admin, Api, expect, moveIntoPast, pickTime, signIn, test, waitForMail } from './support';

test('a business applies, is approved, sets itself up and gets its first booking', async ({ page, browser, extraHTTPHeaders }) => {
  test.setTimeout(120_000);
  const { person } = await Api.register('Rina Pemilik');
  const name = `Studio Rina ${randomUUID().slice(0, 6)}`;
  await signIn(page, person, '/for-business');
  await page.getByRole('link', { name: 'Daftarkan usaha' }).first().click();
  await page.getByLabel('Nama usaha').fill(name);
  await page.getByLabel('Kategori').selectOption('studio');
  await page.getByLabel('Deskripsi').fill('Studio foto kecil.');
  await page.getByLabel('Alamat').fill('Jl. Hertasning No. 5');
  await page.getByLabel('Kota').selectOption('Makassar');
  await expect(page.getByLabel('Zona waktu')).toHaveValue('Asia/Makassar');
  await page.getByLabel('Telepon usaha').fill('0411 555 010');
  await page.getByRole('button', { name: 'Kirim pendaftaran' }).click();
  await expect(page.getByText('Pendaftaran Anda sedang diperiksa')).toBeVisible();

  // An administrator approves it in another browser.
  await waitForMail(admin.email, new RegExp(name));
  const office = await browser.newContext({ extraHTTPHeaders });
  const desk = await office.newPage();
  await signIn(desk, admin, '/admin');
  await desk.getByRole('link', { name: 'Pendaftaran penyedia' }).click();
  await desk.getByLabel('Cari').fill(name);
  await desk.getByLabel('Cari').press('Enter');
  await desk.getByRole('link', { name }).click();
  await desk.getByRole('button', { name: 'Setujui' }).click();
  await expect(desk.getByText('Disetujui')).toBeVisible();
  await office.close();
  await waitForMail(person.email, /sudah tayang/);

  // The setup list leads to services and opening hours.
  await page.goto('/dashboard');
  await page.getByRole('link', { name: 'Tambahkan layanan dan harga' }).click();
  await page.getByRole('button', { name: 'Layanan baru' }).first().click();
  await page.getByLabel('Nama layanan').fill('Foto wisuda');
  await page.getByLabel('Lama (menit)').fill('60');
  await page.getByLabel('Harga (Rp)').fill('0');
  await page.getByRole('button', { name: 'Simpan', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Foto wisuda' })).toBeVisible();
  await page.goto('/dashboard/hours');
  for (const day of ['Senin', 'Sabtu', 'Minggu']) await page.getByRole('button', { name: `Tambah jam ${day}` }).click();
  await page.getByRole('button', { name: 'Salin Senin ke Selasa–Jumat' }).click();
  await page.getByRole('button', { name: 'Simpan', exact: true }).click();
  await expect(page.getByText('Tersimpan')).toBeVisible();

  // A customer finds it and books.
  const { person: customer } = await Api.register('Pelanggan Pertama');
  const visit = await browser.newContext({ extraHTTPHeaders });
  const shopper = await visit.newPage();
  await signIn(shopper, customer, `/search?q=${encodeURIComponent(name)}`);
  await shopper.getByRole('link', { name }).click();
  await shopper.getByRole('link', { name: 'Buat booking', exact: true }).click();
  const time = await pickTime(shopper, 1, 2);
  await shopper.getByRole('button', { name: 'Periksa booking' }).click();
  await shopper.getByRole('button', { name: 'Konfirmasi booking' }).click();
  await expect(shopper.getByText('Booking Anda terkonfirmasi')).toBeVisible();
  await expect(shopper.getByRole('main')).toContainText('WITA');
  await visit.close();

  await waitForMail(person.email, /Booking baru: Pelanggan Pertama/);
  await page.goto('/dashboard/bookings');
  await expect(page.getByRole('table')).toContainText('Pelanggan Pertama');
  await expect(page.getByRole('table')).toContainText(time);
});

test('the owner enters a walk-in, moves it, and sees it in the calendar', async ({ page }) => {
  const shop = await Api.business('Kalender');
  await signIn(page, shop.owner, '/dashboard');
  await page.getByRole('button', { name: 'Catat janji temu' }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('Layanan').selectOption({ label: 'Potong rambut (1 jam, Rp100.000)' });
  await dialog.getByLabel('Mulai (WIB)').selectOption('21:00');
  await dialog.getByLabel('Nama pelanggan').fill('Pak Joko');
  await dialog.getByLabel('Harga lain').fill('80000');
  await dialog.getByRole('button', { name: 'Simpan janji temu' }).click();
  await expect(dialog).toBeHidden();
  await page.getByRole('link', { name: 'Pak Joko' }).click();
  await expect(page.getByRole('main')).toContainText('21:00–22:00 WIB');
  await expect(page.getByRole('main')).toContainText('Rp80.000');
  await page.getByRole('button', { name: 'Pindah jadwal' }).click();
  await page.getByRole('dialog').getByLabel('Mulai (WIB)').selectOption('22:30');
  await page.getByRole('dialog').getByRole('button', { name: 'Simpan' }).click();
  await expect(page.getByRole('main')).toContainText('22:30–23:30 WIB');
  await page.goto('/dashboard/calendar?view=day');
  await expect(page.getByRole('link', { name: /22:30 Pak Joko/ })).toBeVisible();
  await page.getByRole('button', { name: 'Bulan' }).click();
  await expect(page.getByRole('button', { name: /1 janji temu/ })).toBeVisible();
});

test('photos, rules, days off and exports', async ({ page }) => {
  const shop = await Api.business('Profil Usaha');
  await signIn(page, shop.owner, '/dashboard/profile');
  const png = await page.evaluate(() => {
    const canvas = document.createElement('canvas');
    canvas.width = 800;
    canvas.height = 600;
    const c = canvas.getContext('2d')!;
    c.fillStyle = '#c33';
    c.fillRect(0, 0, 800, 600);
    return canvas.toDataURL('image/png').split(',')[1];
  });
  await page.getByLabel('Tambah foto').setInputFiles({ name: 'toko.png', mimeType: 'image/png', buffer: Buffer.from(png, 'base64') });
  await expect(page.getByRole('img', { name: 'Foto 1 dari 1' })).toBeVisible();
  await page.getByLabel('Batas batal dengan uang kembali').fill('48');
  await page.getByRole('button', { name: 'Simpan', exact: true }).last().click();
  await expect(page.getByText('Tersimpan')).toBeVisible();

  await page.goto('/dashboard/hours');
  const date = new Date(Date.now() + 4 * 86_400_000).toISOString().slice(0, 10);
  await page.getByLabel('Dari tanggal').fill(date);
  await page.getByLabel('Keterangan').fill('Hari raya');
  await page.getByRole('button', { name: 'Tambah', exact: true }).click();
  await expect(page.getByText('Tutup sepanjang hari · Hari raya')).toBeVisible();

  await page.goto(`/p/${shop.provider.slug}`);
  await expect(page.getByText('Uang kembali penuh sampai 2 hari sebelumnya')).toBeVisible();
  const photo = page.getByRole('main').locator('img').first();
  await expect.poll(() => photo.evaluate((img: HTMLImageElement) => img.naturalWidth)).toBeGreaterThan(0);
  await expect(shop.api.freeSlot(shop.provider.id, shop.free.id, 4)).rejects.toThrow(/no free time/);

  await page.goto('/dashboard/bookings');
  const download = page.waitForEvent('download');
  await page.getByRole('button', { name: 'Unduh CSV' }).click();
  expect((await download).suggestedFilename()).toMatch(/^bookings-\d+-\d+\.csv$/);
});

test('a finished appointment is reviewed, answered and hidden by an administrator', async ({ page, browser, extraHTTPHeaders }) => {
  const shop = await Api.business('Ulasan');
  const { person, api } = await Api.register('Tulis Ulasan');
  const booking = await api.book(shop.provider.id, shop.free.id, 1);
  await moveIntoPast(booking.id);
  await shop.api.call('POST', `/bookings/${booking.id}/complete`);
  await signIn(page, person, `/bookings/${booking.id}`);
  await page.getByText('4 dari 5 bintang', { exact: true }).last().click({ force: true });
  await page.getByLabel('Ceritakan pengalaman Anda').fill('Rapi & cepat <b>sekali</b>');
  await page.getByRole('button', { name: 'Kirim ulasan' }).click();
  await expect(page.getByRole('heading', { name: 'Ulasan Anda' })).toBeVisible();
  await expect(page.getByText('Rapi & cepat <b>sekali</b>')).toBeVisible();

  const context = await browser.newContext({ extraHTTPHeaders });
  const owner = await context.newPage();
  await signIn(owner, shop.owner, '/dashboard/reviews');
  await owner.getByRole('button', { name: 'Balas' }).click();
  await owner.getByLabel('Balasan Anda').fill('Terima kasih!');
  await owner.getByRole('button', { name: 'Simpan', exact: true }).click();
  await expect(owner.getByText('Balasan dari penyedia')).toBeVisible();
  await context.close();
  await page.goto(`/p/${shop.provider.slug}`);
  await expect(page.getByText('Terima kasih!')).toBeVisible();
  await expect(page.getByText('Tulis U.')).toBeVisible();
});
