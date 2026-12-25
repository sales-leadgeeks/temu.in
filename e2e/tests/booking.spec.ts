import { Api, baseURL, expect, payOnMidtrans, pickTime, settle, signIn, test, waitForMail } from './support';

test('a guest chooses a time, signs in, pays and gets a confirmation', async ({ page }) => {
  const shop = await Api.business('Salon Harum');
  const { person } = await Api.register('Budi Uji');
  await page.goto('/');
  await page.getByLabel('Layanan atau nama usaha').fill(shop.provider.name);
  await page.getByRole('main').getByRole('button', { name: 'Cari', exact: true }).click();
  await page.getByRole('link', { name: shop.provider.name }).click();
  await page.getByRole('link', { name: 'Pilih waktu untuk Potong rambut' }).click();
  const time = await pickTime(page, 4, 2);

  await page.getByLabel('Atas nama').fill('Budi Uji');
  await page.getByLabel('Catatan').fill('Kulit kepala sensitif');
  await page.getByRole('button', { name: 'Periksa booking' }).click();

  // Signing in half-way keeps every choice.
  await page.getByRole('main').getByRole('link', { name: 'Masuk' }).click();
  await page.getByLabel('Email').fill(person.email);
  await page.getByLabel('Kata sandi', { exact: true }).fill(person.password);
  await page.getByRole('main').getByRole('button', { name: 'Masuk', exact: true }).click();
  await expect(page.getByText('Sebelum Anda konfirmasi')).toBeVisible();
  await expect(page.getByRole('main')).toContainText(time);
  await page.getByRole('button', { name: 'Booking dan bayar Rp100.000' }).click();

  // The hosted payment page of the fake Midtrans.
  await payOnMidtrans(page, 'QRIS');

  await expect(page.getByText('Booking Anda terkonfirmasi')).toBeVisible({ timeout: 20_000 });
  expect(page.url()).toMatch(/\/bookings\/\d+$/);
  await expect(page.getByText('Kulit kepala sensitif')).toBeVisible();
  await expect(page.getByText('Lunas')).toBeVisible();
  const mail = await waitForMail(person.email, new RegExp(`Booking dikonfirmasi: ${shop.provider.name}`));
  expect(mail.Text).toContain(time);
  await waitForMail(person.email, /Bukti pembayaran Rp100\.000/);

  await page.getByRole('link', { name: 'Bukti pembayaran' }).click();
  await expect(page.getByRole('heading', { name: 'Bukti pembayaran' })).toBeVisible();
  await expect(page.getByRole('main')).toContainText('Rp100.000');
  await page.goto('/notifications');
  await page.getByRole('link', { name: new RegExp(`Booking dikonfirmasi: ${shop.provider.name}`) }).click();
  await expect(page.getByText('Terkonfirmasi')).toBeVisible();
});

test('a declined payment can be tried again while the time is held', async ({ page }) => {
  const shop = await Api.business('Bayar Ulang');
  const { person, api } = await Api.register('Bayar Lagi');
  const booking = await api.book(shop.provider.id, shop.paid.id, 3);
  await signIn(page, person, `/bookings/${booking.id}`);
  await expect(page.getByText(/Bayar dalam \d+:\d\d/)).toBeVisible();
  await page.getByRole('button', { name: 'Bayar Rp100.000' }).click();
  await page.getByRole('button', { name: 'Tolak pembayaran' }).click();
  await page.getByRole('link', { name: 'Kembali ke Temu.in' }).click();
  await expect(page.getByText('Pembayaran ditolak')).toBeVisible({ timeout: 20_000 });
  await page.getByRole('button', { name: 'Bayar lagi' }).click();
  await payOnMidtrans(page, 'GoPay');
  await expect(page.getByText('Booking Anda terkonfirmasi')).toBeVisible({ timeout: 20_000 });
});

test('leaving the payment page keeps the time, and cancelling frees it', async ({ page }) => {
  const shop = await Api.business('Belum Bayar');
  const { person, api } = await Api.register('Batal Bayar');
  const booking = await api.book(shop.provider.id, shop.paid.id, 3);
  await signIn(page, person, '/bookings');
  await expect(page.getByText(/^Belum dibayar\. Bayar sebelum .+ WIB\.$/)).toBeVisible();
  await page.getByRole('link', { name: 'Potong rambut' }).click();
  await page.getByRole('button', { name: 'Batalkan booking' }).click();
  await page.getByRole('button', { name: 'Ya, batalkan' }).click();
  await expect(page.getByRole('main').getByText('Dibatalkan', { exact: true })).toBeVisible();
  const slot = await api.freeSlot(shop.provider.id, shop.paid.id, 3);
  expect(slot.start_time).toBe('08:00');
  expect(booking.id).toBeGreaterThan(0);
});

test('cancelling before the deadline shows the refund first and pays it back', async ({ page }) => {
  const shop = await Api.business('Uang Kembali');
  const { person, api } = await Api.register('Uang Kembali');
  const booking = await api.book(shop.provider.id, shop.paid.id, 5);
  await settle(booking.payment!.order_id);
  await signIn(page, person, `/bookings/${booking.id}`);
  await page.getByRole('button', { name: 'Batalkan booking' }).click();
  await expect(page.getByRole('dialog')).toContainText('Rp100.000 dikembalikan penuh');
  await page.getByLabel('Alasan pembatalan').fill('Sakit');
  await page.getByRole('button', { name: 'Ya, batalkan' }).click();
  await expect(page.getByText('Rp100.000 sedang dikembalikan')).toBeVisible();
  await waitForMail(person.email, /Booking dibatalkan/);
  await waitForMail(person.email, /Dana dikembalikan: Rp100\.000/);
  await page.reload();
  await expect(page.getByText('Rp100.000 sudah dikembalikan')).toBeVisible();
});

test('an appointment moves to another day at the same price', async ({ page }) => {
  const shop = await Api.business('Pindah Jadwal');
  const { person, api } = await Api.register('Pindah Hari');
  const booking = await api.book(shop.provider.id, shop.paid.id, 5);
  await settle(booking.payment!.order_id);
  await signIn(page, person, `/bookings/${booking.id}`);
  await page.getByRole('button', { name: 'Pindah jadwal' }).click();
  const dialog = page.getByRole('dialog');
  const time = await pickTime(dialog, 1, 3);
  await dialog.getByRole('button', { name: /^Pindah ke/ }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByRole('main')).toContainText(time);
  await waitForMail(person.email, /Jadwal booking diubah/);
  await waitForMail(shop.owner.email, /Jadwal booking diubah/);
});

test.describe('races', () => {
  test.use({ allowedErrors: [/409/] });

  test('a time that is taken in the last moment sends the customer back to the calendar', async ({ page }) => {
    const shop = await Api.business('Rebutan');
    const { person } = await Api.register('Kalah Cepat');
    const { api: rival } = await Api.register('Lebih Cepat');
    await signIn(page, person, `/p/${shop.provider.slug}/book?service=${shop.free.id}`);
    const time = await pickTime(page, 2, 0);
    await page.getByRole('button', { name: 'Periksa booking' }).click();
    const date = new URL(page.url()).searchParams.get('date')!;
    await rival.call('POST', '/bookings', { provider_id: shop.provider.id, service_id: shop.free.id, customer_name: 'Lebih Cepat', slot: { date, start_time: time, end_time: `${time.slice(0, 3)}30` } });
    await page.getByRole('button', { name: 'Konfirmasi booking' }).click();
    await expect(page.getByText('Waktu itu baru saja diambil orang lain. Pilih waktu lain.')).toBeVisible();
    await expect(page.locator('button[name="slot"]', { hasText: time })).toHaveCount(0);
    await page.locator('button[name="slot"]').first().click();
    // The details are still there, so only the confirmation is left.
    await page.getByRole('button', { name: 'Konfirmasi booking' }).click();
    await expect(page.getByText('Booking Anda terkonfirmasi')).toBeVisible();
  });
});

test('an unverified customer is asked to verify and can go on without starting over', async ({ page }) => {
  const shop = await Api.business('Belum Verifikasi');
  await page.goto(`/p/${shop.provider.slug}/book?service=${shop.free.id}`);
  await pickTime(page);
  await page.getByLabel('Atas nama').fill('Baru Daftar');
  await page.getByRole('button', { name: 'Periksa booking' }).click();
  await page.getByRole('main').getByRole('link', { name: 'Buat akun' }).click();
  const email = `baru.${Date.now()}.${Math.random().toString(36).slice(2, 6)}@temu.test`;
  await page.getByLabel('Nama lengkap').fill('Baru Daftar');
  await page.getByLabel('Email').fill(email);
  await page.getByLabel('Kata sandi', { exact: true }).fill('kucing terbang tinggi');
  await page.getByRole('main').getByRole('button', { name: 'Buat akun' }).click();
  await expect(page.getByText('Verifikasi email Anda dulu')).toBeVisible();
  const mail = await waitForMail(email, /Verifikasi email/);
  await new Api().call('POST', '/auth/verify-email', { token: /token=([\w-]+)/.exec(mail.Text)![1] });
  await page.getByRole('button', { name: 'Sudah saya buka' }).click();
  await page.getByRole('button', { name: 'Konfirmasi booking' }).click();
  await expect(page.getByText('Booking Anda terkonfirmasi')).toBeVisible();
});

test('favourites and an unknown page', async ({ page }) => {
  const { person } = await Api.register('Suka Salon');
  await signIn(page, person, '/p/salon-melati');
  await page.getByRole('button', { name: 'Simpan' }).click();
  await expect(page.getByRole('button', { name: 'Tersimpan' })).toBeVisible();
  await page.goto('/favorites');
  await expect(page.getByRole('link', { name: 'Salon Melati' })).toBeVisible();
  await page.goto('/halaman-yang-tidak-ada');
  await expect(page.getByRole('heading', { name: 'Halaman ini tidak ada' })).toBeVisible();
  await page.goto('/admin');
  await expect(page.getByRole('heading', { name: 'Halaman ini tidak ada' })).toBeVisible();
  expect(page.url()).toBe(`${baseURL}/admin`);
});
