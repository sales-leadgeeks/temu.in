import { randomUUID } from 'node:crypto';
import { Api, expect, signIn, test, waitForMail } from './support';
import type { Page } from '@playwright/test';

/** Answers on the page of the fake Google server. */
async function beAt(page: Page, email: string, action: 'Continue' | 'Cancel' = 'Continue') {
  await expect(page.getByRole('heading', { name: 'Fake Google' })).toBeVisible();
  if (action === 'Continue') await page.getByLabel('Email', { exact: true }).fill(email);
  await page.getByRole('button', { name: action }).click();
}

test('somebody new comes in with Google and can create a password', async ({ page }) => {
  const email = `baru.${randomUUID().slice(0, 8)}@gmail.com`;
  await page.goto('/favorites');
  await page.getByRole('button', { name: 'Masuk dengan Google' }).click();
  await beAt(page, '', 'Cancel');
  await expect(page.getByText('Anda membatalkan masuk dengan Google.')).toBeVisible();
  await page.getByRole('link', { name: 'Kembali ke halaman masuk' }).click();
  await page.getByRole('button', { name: 'Masuk dengan Google' }).click();
  await beAt(page, email);
  await expect(page).toHaveURL('/favorites');

  // The session survives a reload like any other.
  await page.goto('/account/security');
  await expect(page.getByText('belum punya kata sandi')).toBeVisible();
  await page.getByRole('button', { name: 'Buat kata sandi lewat email' }).click();
  await waitForMail(email, /kata sandi/i);
});

test('an existing account keeps its password and links Google itself', async ({ page, browser, extraHTTPHeaders }) => {
  const { person } = await Api.register('Punya Akun');
  await page.goto('/login');
  await page.getByRole('button', { name: 'Masuk dengan Google' }).click();
  await beAt(page, person.email);
  await expect(page.getByText('Email ini sudah punya akun Temu.in')).toBeVisible();

  await signIn(page, person, '/account/security');
  await page.getByRole('button', { name: 'Hubungkan Google' }).click();
  await page.getByRole('dialog').getByLabel('Kata sandi saat ini').fill(person.password);
  await page.getByRole('dialog').getByRole('button', { name: 'Hubungkan Google' }).click();
  await beAt(page, person.email);
  await expect(page.getByText('Terhubung', { exact: true })).toBeVisible();
  await waitForMail(person.email, /Akun Google terhubung/);

  const other = await browser.newContext({ extraHTTPHeaders });
  const phone = await other.newPage();
  await phone.goto('/register');
  await phone.getByRole('button', { name: 'Daftar dengan Google' }).click();
  await beAt(phone, person.email);
  await expect(phone).toHaveURL('/');
  await phone.goto('/account');
  await expect(phone.getByLabel('Email')).toHaveValue(person.email);
  await other.close();

  await page.getByRole('button', { name: 'Lepas Google' }).click();
  await page.getByRole('dialog').getByLabel('Kata sandi saat ini').fill(person.password);
  await page.getByRole('dialog').getByRole('button', { name: 'Lepas Google' }).click();
  await expect(page.getByText('Belum terhubung')).toBeVisible();
});
