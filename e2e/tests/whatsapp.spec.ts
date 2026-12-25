import { Api, expect, makeReminderDue, signIn, test } from './support';

const whatsapp = process.env.E2E_WHATSAPP_URL ?? 'http://localhost:8092';

test('somebody who agrees gets a reminder on WhatsApp', async ({ page }) => {
  // The job that looks for due reminders runs once a minute.
  test.setTimeout(150_000);
  const shop = await Api.business('Pengingat');
  const { person, api } = await Api.register('Pelupa');
  await signIn(page, person, '/account');
  const reminder = page.getByRole('switch', { name: 'Pengingat lewat WhatsApp' });
  await expect(reminder).toBeDisabled();
  const phone = `0812${String(Date.now()).slice(-8)}`;
  await page.getByLabel('Nomor telepon').fill(phone);
  await page.getByRole('button', { name: 'Simpan', exact: true }).click();
  await expect(reminder).toBeEnabled();
  await reminder.click();
  await expect(reminder).toBeChecked();
  await expect(page.getByText(`Saya setuju menerima pengingat janji temu di WhatsApp ${phone}`)).toBeVisible();

  const booking = await api.book(shop.provider.id, shop.free.id, 3);
  await makeReminderDue(booking.id);
  const to = `62${phone.slice(1)}`;
  const sent = async () => (await (await fetch(`${whatsapp}/messages?to=${to}`)).json()) as { template: string; language: string; values: Record<string, string> }[];
  await expect.poll(sent, { timeout: 90_000, intervals: [2000] }).toEqual([expect.objectContaining({ template: 'temu_in_pengingat_janji', language: 'id', values: expect.objectContaining({ business: shop.provider.name, service: 'Konsultasi' }) })]);
});
