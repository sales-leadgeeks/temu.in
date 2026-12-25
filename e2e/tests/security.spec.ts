import { createHmac } from 'node:crypto';
import { admin, Api, expect, signIn, test, waitForMail, type Person } from './support';
import type { Page } from '@playwright/test';

/** What an authenticator app shows (RFC 6238). */
function totp(secret: string, step = 0): string {
  const bits = [...secret].map((c) => 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'.indexOf(c).toString(2).padStart(5, '0')).join('');
  const key = Buffer.from(bits.match(/.{8}/g)!.map((b) => parseInt(b, 2)));
  const counter = Buffer.alloc(8);
  counter.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30_000) + step));
  const sum = createHmac('sha1', key).update(counter).digest();
  return String((sum.readUInt32BE(sum[19] & 15) & 0x7fffffff) % 1_000_000).padStart(6, '0');
}

async function passwordStep(page: Page, person: Person) {
  await page.goto('/login');
  await page.getByLabel('Email').fill(person.email);
  await page.getByLabel('Kata sandi', { exact: true }).fill(person.password);
  await page.getByRole('button', { name: 'Masuk', exact: true }).click();
}

test.use({ allowedErrors: [/401|403/] });

test('two-factor sign-in, recovery codes, other devices, and help from an administrator', async ({ page, browser, extraHTTPHeaders }) => {
  const { person } = await Api.register('Hati-hati');
  await signIn(page, person, '/account/security');
  await page.getByRole('button', { name: 'Aktifkan verifikasi dua langkah' }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('Kata sandi saat ini').fill(person.password);
  await dialog.getByRole('button', { name: 'Lanjut' }).click();
  await expect(dialog.getByRole('img', { name: 'Kode QR untuk aplikasi autentikator' })).toBeVisible();
  const secret = (await dialog.locator('code').innerText()).replaceAll(' ', '');
  await dialog.getByLabel('Kode verifikasi').fill(totp(secret));
  await dialog.getByRole('button', { name: 'Aktifkan', exact: true }).click();
  await expect(dialog.getByRole('listitem')).toHaveCount(10);
  const recovery = await dialog.getByRole('listitem').allInnerTexts();
  await dialog.getByRole('button', { name: 'Sudah saya simpan' }).click();
  await expect(page.getByText('Aktif', { exact: true })).toBeVisible();
  await waitForMail(person.email, /Keamanan akun Temu\.in/);

  // Another device: wrong code, then the next one of the app.
  const other = await browser.newContext({ extraHTTPHeaders });
  const phone = await other.newPage();
  await passwordStep(phone, person);
  await expect(phone.getByLabel('Kode verifikasi')).toBeFocused();
  await phone.getByLabel('Kode verifikasi').fill('000000');
  await phone.getByRole('button', { name: 'Masuk', exact: true }).click();
  await expect(phone.getByRole('alert')).toContainText('Kode salah');
  await phone.getByLabel('Kode verifikasi').fill(totp(secret, 1));
  await phone.getByRole('button', { name: 'Masuk', exact: true }).click();
  await expect(phone).toHaveURL('/');

  // The first device signs it out again.
  await page.reload();
  await expect(page.getByText('Perangkat ini')).toBeVisible();
  await page.getByRole('button', { name: /^Keluarkan (Chrome|Safari|Perangkat)/ }).click();
  await expect(page.getByText('Perangkat dikeluarkan')).toBeVisible();
  await phone.goto('/account');
  await expect(phone).toHaveURL(/\/login/);

  await passwordStep(phone, person);
  await phone.getByLabel('Kode verifikasi').fill(recovery[0].toLowerCase());
  await phone.getByRole('button', { name: 'Masuk', exact: true }).click();
  await expect(phone).toHaveURL('/');
  await other.close();

  // Phone and codes lost: an administrator switches it off.
  const office = await browser.newContext({ extraHTTPHeaders });
  const desk = await office.newPage();
  await signIn(desk, admin, `/admin/users?q=${encodeURIComponent(person.email)}`);
  await desk.getByRole('button', { name: 'Matikan dua langkah' }).click();
  await desk.getByRole('dialog').getByRole('button', { name: 'Matikan dua langkah' }).click();
  await expect(desk.getByText('Tersimpan')).toBeVisible();
  await expect(desk.getByRole('button', { name: 'Matikan dua langkah' })).toHaveCount(0);
  await office.close();
  const last = await browser.newContext({ extraHTTPHeaders });
  const again = await last.newPage();
  await signIn(again, person, '/account');
  await expect(again.getByRole('heading', { name: 'Pengaturan akun' })).toBeVisible();
  await last.close();
});
