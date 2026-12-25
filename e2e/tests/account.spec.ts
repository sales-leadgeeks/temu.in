import { Api, baseURL, expect, linkIn, signIn, test, waitForMail } from './support';

test('a new customer registers, verifies the email and stays signed in', async ({ page }) => {
  const email = `nina.${Date.now()}.${Math.random().toString(36).slice(2, 6)}@temu.test`;
  await page.goto('/register');
  await page.getByLabel('Nama lengkap').fill('Nina Baru');
  await page.getByLabel('Email').fill(email);
  await page.getByLabel('Kata sandi', { exact: true }).fill('pendek');
  await page.getByRole('main').getByRole('button', { name: 'Buat akun' }).click();
  await expect(page.getByText('Minimal 10 karakter', { exact: true })).toBeVisible();
  await page.getByLabel('Kata sandi', { exact: true }).fill('kucing terbang tinggi');
  await page.getByRole('main').getByRole('button', { name: 'Buat akun' }).click();

  await expect(page.getByText(`Buka tautan yang kami kirim ke ${email}`)).toBeVisible();
  await page.goto(linkIn(await waitForMail(email, /Verifikasi email/)));
  await expect(page.getByRole('heading', { name: 'Email Anda terverifikasi' })).toBeVisible();

  // A reload restores the session from the cookie; nothing is kept in storage.
  await page.goto('/account');
  await expect(page.getByLabel('Email', { exact: true })).toHaveValue(email);
  await page.reload();
  await expect(page.getByRole('heading', { name: 'Pengaturan akun' })).toBeVisible();
  expect(await page.evaluate(() => JSON.stringify({ ...localStorage, ...sessionStorage }))).not.toMatch(/eyJ/);

  await page.getByRole('button', { name: 'Menu' }).click();
  await page.getByRole('menuitem', { name: 'Keluar' }).click();
  await expect(page).toHaveURL(`${baseURL}/`);
  await page.goto('/account');
  await expect(page).toHaveURL(/\/login\?next=%2Faccount/);
});

test.describe('refused sign-ins', () => {
  test.use({ allowedErrors: [/401/] });

  test('a wrong password shows a message and the form keeps working', async ({ page }) => {
    const { person } = await Api.register('Salah Sandi');
    await page.goto('/login');
    await page.getByLabel('Email').fill(person.email);
    await page.getByLabel('Kata sandi', { exact: true }).fill('bukan-ini-sandinya');
    await page.getByRole('main').getByRole('button', { name: 'Masuk', exact: true }).click();
    await expect(page.getByRole('alert')).toHaveText('Email atau kata sandi salah.');
    await page.getByLabel('Kata sandi', { exact: true }).fill(person.password);
    await page.getByRole('main').getByRole('button', { name: 'Masuk', exact: true }).click();
    await expect(page).toHaveURL(`${baseURL}/`);
  });
});

test('a forgotten password is replaced through the email', async ({ page }) => {
  const { person } = await Api.register('Lupa Sandi');
  await page.goto('/login');
  await page.getByRole('link', { name: 'Lupa kata sandi?' }).click();
  await expect(page.getByRole('heading', { name: 'Atur ulang kata sandi' })).toBeVisible();
  await page.getByLabel('Email').fill(person.email);
  await page.getByRole('button', { name: 'Kirim tautan' }).click();
  await expect(page.getByText('Periksa email Anda')).toBeVisible();
  const link = linkIn(await waitForMail(person.email, /Atur ulang kata sandi/));
  await page.goto(link);
  await page.getByLabel('Kata sandi baru').fill('burung-hantu-malam');
  await page.getByRole('button', { name: 'Simpan kata sandi' }).click();
  await expect(page.getByText('Kata sandi Anda sudah diubah')).toBeVisible();
  await signIn(page, { email: person.email, password: 'burung-hantu-malam' });
});

test('settings are saved, the language applies everywhere, and an account can be deleted', async ({ page }) => {
  const { person } = await Api.register('Ganti Data');
  await signIn(page, person, '/account');
  await page.getByLabel('Nomor telepon').fill('0812 3456 7890');
  await page.getByLabel('Bahasa').selectOption('en');
  await page.getByRole('button', { name: 'Simpan', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Account settings' })).toBeVisible();
  await expect(page.locator('html')).toHaveAttribute('lang', 'en');
  await page.getByRole('switch', { name: 'Reminders', exact: true }).click();
  await expect(page.getByRole('switch', { name: 'Reminders', exact: true })).not.toBeChecked();
  await page.reload();
  await expect(page.getByLabel('Phone number')).toHaveValue('0812 3456 7890');
  await expect(page.getByRole('switch', { name: 'Reminders', exact: true })).not.toBeChecked();

  const download = page.waitForEvent('download');
  await page.getByRole('button', { name: 'Download my data' }).click();
  expect((await download).suggestedFilename()).toBe('temu-in-data.json');

  await page.getByRole('button', { name: 'Delete account' }).click();
  await page.getByRole('dialog').getByLabel('Current password').fill(person.password);
  await page.getByRole('button', { name: 'Delete my account' }).click();
  await expect(page).toHaveURL(`${baseURL}/`);
  await waitForMail(person.email, /account was deleted/);
});
