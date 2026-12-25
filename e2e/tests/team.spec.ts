import { Api, expect, pickTime, signIn, test, waitForMail } from './support';

test.describe('a team', () => {
  // Removing somebody with an open appointment is refused, on purpose.
  test.use({ allowedErrors: [/status of 409/] });

  test('two people take appointments at the same time, and one can stand in for the other', async ({ page, browser, extraHTTPHeaders }) => {
    test.setTimeout(120_000);
    const shop = await Api.business('Tim Kecil');
    await signIn(page, shop.owner, '/dashboard/team');

    // The second person makes names necessary.
    await page.getByRole('button', { name: 'Tambah orang' }).click();
    await page.getByLabel('Nama orang pertama').fill('Ani');
    await page.getByLabel('Nama', { exact: true }).fill('Cici');
    await page.getByRole('button', { name: 'Simpan', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'Cici' })).toBeVisible();
    await expect(page.getByRole('heading', { name: 'Ani' })).toBeVisible();

    // She has no hours yet; they are her own.
    await page.getByRole('link', { name: 'Jam kerja Cici' }).click();
    await expect(page.getByLabel('Jam kerja siapa')).toHaveValue(/.+/);
    await expect(page.getByText('Tutup', { exact: true })).toHaveCount(7);
    for (const day of ['Senin', 'Sabtu', 'Minggu']) await page.getByRole('button', { name: `Tambah jam ${day}` }).click();
    await page.getByRole('button', { name: 'Salin Senin ke Selasa–Jumat' }).click();
    await page.getByRole('button', { name: 'Simpan', exact: true }).click();
    await expect(page.getByText('Tersimpan').last()).toBeVisible();

    // One customer wants Cici, another takes the same time with anyone.
    const first = await Api.register('Ingin Cici');
    const visit = await browser.newContext({ extraHTTPHeaders });
    const shopper = await visit.newPage();
    await signIn(shopper, first.person, `/p/${shop.provider.slug}/book?service=${shop.free.id}`);
    await shopper.getByText('Cici', { exact: true }).click();
    const time = await pickTime(shopper, 1);
    await shopper.getByRole('button', { name: 'Periksa booking' }).click();
    await expect(shopper.getByRole('main')).toContainText('Cici');
    await shopper.getByRole('button', { name: 'Konfirmasi booking' }).click();
    await expect(shopper.getByText('Booking Anda terkonfirmasi')).toBeVisible();
    await expect(shopper.getByRole('main')).toContainText('Cici');
    const mine = shopper.url();
    const { booking } = await first.api.call<{ booking: { booking_date: string; start_time: string; end_time: string } }>('GET', `/bookings/${mine.split('/').pop()}`);
    const second = await Api.register('Siapa Saja');
    const slot = { date: booking.booking_date, start_time: booking.start_time, end_time: booking.end_time };
    const { booking: other } = await second.api.call<{ booking: { id: number; staff_name: string } }>('POST', '/bookings', { provider_id: shop.provider.id, service_id: shop.free.id, customer_name: 'Siapa Saja', slot });
    expect(other.staff_name).toBe('Ani');
    const third = await Api.register('Terlambat');
    await expect(third.api.call('POST', '/bookings', { provider_id: shop.provider.id, service_id: shop.free.id, customer_name: 'Terlambat', slot })).rejects.toThrow(/slot_taken/);

    // Both are in the calendar, next to each other.
    await page.goto(`/dashboard/calendar?view=day&date=${slot.date}`);
    const blocks = page.getByRole('link', { name: new RegExp(`${time} (Ingin Cici|Siapa Saja)`) });
    await expect(blocks).toHaveCount(2);
    const [a, b] = [(await blocks.nth(0).boundingBox())!, (await blocks.nth(1).boundingBox())!];
    expect(a.x + a.width <= b.x || b.x + b.width <= a.x).toBe(true);
    await page.getByLabel('Dengan').selectOption('Cici');
    await expect(blocks).toHaveCount(1);

    // Cici cannot leave with an appointment open. Once Ani is free, she takes it over.
    await page.goto('/dashboard/team');
    await page.getByRole('button', { name: 'Hapus Cici' }).click();
    await page.getByRole('button', { name: 'Hapus', exact: true }).click();
    await expect(page.getByRole('alert')).toContainText('masih punya janji temu');
    await second.api.call('POST', `/bookings/${other.id}/cancel`, { reason: 'Tidak jadi' });
    await page.goto(`/dashboard/bookings/${mine.split('/').pop()}`);
    await page.getByRole('button', { name: 'Serahkan ke orang lain' }).click();
    await page.getByRole('dialog').getByLabel('Dengan').selectOption('Ani');
    await page.getByRole('dialog').getByRole('button', { name: 'Serahkan ke orang lain' }).click();
    await expect(page.getByText('Janji temu sudah diserahkan')).toBeVisible();
    await waitForMail(first.person.email, /dengan orang lain/);
    await shopper.reload();
    await expect(shopper.getByRole('main')).toContainText('Ani');
    await visit.close();

    await page.goto('/dashboard/team');
    await page.getByRole('button', { name: 'Hapus Cici' }).click();
    await page.getByRole('button', { name: 'Hapus', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'Cici' })).toHaveCount(0);
  });
});
