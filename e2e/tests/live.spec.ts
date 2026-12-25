import { Api, expect, signIn, test } from './support';

test('a time somebody else takes disappears at once', async ({ page }) => {
  const shop = await Api.business('Langsung');
  const rival = await Api.register('Lebih Gesit');
  const { person } = await Api.register('Sedang Memilih');
  const slot = await rival.api.freeSlot(shop.provider.id, shop.free.id, 3);
  const take = (start_time: string, end_time: string) =>
    rival.api.call('POST', '/bookings', { provider_id: shop.provider.id, service_id: shop.free.id, customer_name: 'Lebih Gesit', slot: { ...slot, start_time, end_time } });
  await signIn(page, person, `/p/${shop.provider.slug}/book?service=${shop.free.id}&date=${slot.date}`);

  // Much faster than the page would ask by itself.
  await expect(page.getByRole('button', { name: slot.start_time, exact: true })).toBeVisible();
  await page.waitForTimeout(1000); // the stream is open
  await take(slot.start_time, slot.end_time);
  await expect(page.getByRole('button', { name: slot.start_time, exact: true })).toHaveCount(0, { timeout: 5000 });

  // Also after choosing, while the customer checks the details.
  const next = page.locator('button[name="slot"]').first();
  const chosen = (await next.innerText()).trim();
  await next.click();
  await page.getByRole('button', { name: 'Periksa booking' }).click();
  await expect(page.getByRole('button', { name: 'Konfirmasi booking' })).toBeVisible();
  await page.waitForTimeout(1000);
  const minutes = Number(chosen.slice(0, 2)) * 60 + Number(chosen.slice(3)) + 30;
  await take(chosen, `${String(Math.floor(minutes / 60)).padStart(2, '0')}:${String(minutes % 60).padStart(2, '0')}`);
  await expect(page.getByText('Waktu ini baru saja diambil orang lain')).toBeVisible({ timeout: 5000 });
  await page.getByRole('button', { name: 'Pilih waktu lain' }).click();
  await expect(page.getByRole('grid')).toBeVisible();
});
