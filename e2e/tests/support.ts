import { randomUUID } from 'node:crypto';
import { expect, test as base, type Page } from '@playwright/test';
import { Client } from 'pg';

export const baseURL = process.env.E2E_BASE_URL ?? 'http://localhost:5173';
const mailpit = process.env.E2E_MAILPIT_URL ?? 'http://localhost:8025';
const midtrans = process.env.E2E_MIDTRANS_URL ?? 'http://localhost:8090';

/** Password of every account the development seed creates. */
export const seedPassword = 'kata-sandi-lokal';
export const admin = { email: 'admin@temu.test', password: seedPassword };

export interface Person {
  name: string;
  email: string;
  password: string;
}

/** Sign-in is limited per address, so every test comes from its own. */
function randomAddress() {
  const part = () => 1 + Math.floor(Math.random() * 250);
  return `10.${part()}.${part()}.${part()}`;
}

/** The API as a test uses it to prepare data. */
export class Api {
  private token = '';
  private readonly address = randomAddress();

  async call<T = Record<string, unknown>>(method: string, path: string, body?: unknown): Promise<T> {
    const response = await fetch(`${baseURL}/api${path}`, {
      method,
      headers: { 'Content-Type': 'application/json', 'X-Forwarded-For': this.address, ...(this.token && { Authorization: `Bearer ${this.token}` }) },
      body: body === undefined ? undefined : JSON.stringify(body)
    });
    const text = await response.text();
    if (!response.ok) throw new Error(`${method} ${path}: ${response.status} ${text}`);
    return (text ? JSON.parse(text) : {}) as T;
  }

  async signIn({ email, password }: Pick<Person, 'email' | 'password'>): Promise<this> {
    this.token = (await this.call<{ token: string }>('POST', '/auth/login', { email, password })).token;
    return this;
  }

  /** A new account whose email address is verified through the real message. */
  static async register(name: string): Promise<{ person: Person; api: Api }> {
    const person = { name, email: `${name.toLowerCase().replace(/\W+/g, '.').slice(0, 30)}.${randomUUID().slice(0, 8)}@temu.test`, password: 'kucing terbang tinggi' };
    const api = new Api();
    api.token = (await api.call<{ token: string }>('POST', '/auth/register', { ...person, locale: 'id' })).token;
    const mail = await waitForMail(person.email, /Verifikasi email/);
    await api.call('POST', '/auth/verify-email', { token: new URL(linkIn(mail)).searchParams.get('token') });
    return { person, api };
  }

  /** An approved business with one paid and one free service, open every day. */
  static async business(name: string): Promise<{ owner: Person; api: Api; provider: { id: string; slug: string; name: string; rules: object }; paid: { id: string }; free: { id: string } }> {
    const { person: owner, api } = await Api.register(`Pemilik ${name}`);
    const business_name = `${name} ${randomUUID().slice(0, 6)}`;
    const { provider } = await api.call<{ provider: { id: string; slug: string; rules: object } }>('POST', '/providers', {
      business_name,
      category: 'kecantikan',
      description: 'Dibuat oleh pengujian otomatis.',
      address: 'Jl. Uji Coba No. 1',
      city: 'Bandung',
      phone: '022 5550 100'
    });
    await (await new Api().signIn(admin)).call('POST', `/admin/providers/${provider.id}/decision`, { decision: 'approve' });
    const add = async (service: object) => (await api.call<{ service: { id: string } }>('POST', `/providers/${provider.id}/services`, service)).service;
    const paid = await add({ name: 'Potong rambut', duration: 60, price: 100000 });
    const free = await add({ name: 'Konsultasi', duration: 30, price: 0 });
    const { staff } = await api.call<{ staff: { id: string }[] }>('GET', `/providers/${provider.id}/staff`);
    await api.call('PUT', `/providers/${provider.id}/staff/${staff[0].id}/hours`, { hours: [0, 1, 2, 3, 4, 5, 6].map((day_of_week) => ({ day_of_week, start_time: '08:00', end_time: '20:00' })) });
    return { owner, api, provider: { ...provider, name: business_name }, paid, free };
  }

  /** The first free time from `days` days ahead. */
  async freeSlot(providerId: string, serviceId: string, days: number) {
    const date = new Date(Date.now() + days * 86_400_000).toISOString().slice(0, 10);
    const { slots } = await this.call<{ slots: { date: string; start_time: string; end_time: string }[] }>('GET', `/providers/${providerId}/availability?service_id=${serviceId}&date=${date}`);
    if (!slots.length) throw new Error(`no free time on ${date}`);
    return slots[0];
  }

  async book(providerId: string, serviceId: string, days: number, customer_name = 'Pelanggan Uji') {
    const slot = await this.freeSlot(providerId, serviceId, days);
    return (await this.call<{ booking: { id: number; payment?: { order_id: string } } }>('POST', '/bookings', { provider_id: providerId, service_id: serviceId, customer_name, slot })).booking;
  }
}

/** Decides at the fake Midtrans how a payment ends, without its page. */
export async function settle(orderId: string, status: 'settlement' | 'deny' | 'expire' = 'settlement', payment_type = 'qris') {
  const response = await fetch(`${midtrans}/fake/orders/${orderId}/outcome`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ status, payment_type }) });
  expect(response.ok).toBe(true);
}

/** Pays on the hosted page of the fake Midtrans, which then returns to the app. */
export async function payOnMidtrans(page: Page, method: 'QRIS' | 'GoPay' | 'Kartu kredit') {
  await page.getByLabel('Metode pembayaran').selectOption({ label: method });
  await page.getByRole('button', { name: 'Bayar', exact: true }).click();
}

async function database(query: string, bookingId: number) {
  const client = new Client({ connectionString: process.env.E2E_DATABASE_URL ?? 'postgres://postgres:postgres@localhost:5432/temu_in' });
  await client.connect();
  try {
    await client.query(query, [bookingId]);
  } finally {
    await client.end();
  }
}

/** Tests cannot wait for an appointment to begin, so they move it to three days before. */
export const moveIntoPast = (bookingId: number) =>
  database(
    `UPDATE bookings SET booking_date = booking_date - 3 - d, starts_at = starts_at - (3 + d) * INTERVAL '1 day', ends_at = ends_at - (3 + d) * INTERVAL '1 day',
      blocked_until = blocked_until - (3 + d) * INTERVAL '1 day' FROM (SELECT GREATEST(0, starts_at::date - NOW()::date) AS d FROM bookings WHERE id = $1) x WHERE id = $1`,
    bookingId
  );

/** Makes a booking old enough for a reminder: made days ago, for less than a day from now. */
export const makeReminderDue = (bookingId: number) =>
  database(
    `UPDATE bookings SET created_at = NOW() - INTERVAL '3 days', starts_at = date_trunc('minute', NOW()) + INTERVAL '20 hours', ends_at = date_trunc('minute', NOW()) + INTERVAL '21 hours', blocked_until = date_trunc('minute', NOW()) + INTERVAL '21 hours' WHERE id = $1`,
    bookingId
  );

interface Mail {
  ID: string;
  Subject: string;
  Text: string;
  HTML: string;
  Attachments: { FileName: string }[];
}

export async function waitForMail(to: string, subject: RegExp): Promise<Mail> {
  let found: Mail | undefined;
  await expect
    .poll(
      async () => {
        const list = (await (await fetch(`${mailpit}/api/v1/search?limit=50&query=${encodeURIComponent(`to:"${to}"`)}`)).json()) as { messages: Mail[] };
        found = list.messages.find((m) => subject.test(m.Subject));
        return Boolean(found);
      },
      { message: `email ${subject} to ${to}`, timeout: 30_000, intervals: [300, 500, 1000] }
    )
    .toBe(true);
  return (await (await fetch(`${mailpit}/api/v1/message/${found!.ID}`)).json()) as Mail;
}

export function linkIn(mail: Mail): string {
  const link = /https?:\/\/\S+/.exec(mail.Text)?.[0];
  if (!link) throw new Error(`no link in "${mail.Subject}"`);
  // The stack may be reached through another address than the one in its emails.
  const url = new URL(link);
  return baseURL + url.pathname + url.search;
}

interface Fixtures {
  /** Texts of failed requests a test expects to see, such as a wrong password. */
  allowedErrors: RegExp[];
}

export const test = base.extend<Fixtures>({
  allowedErrors: [[], { option: true }],
  extraHTTPHeaders: async ({}, use) => use({ 'X-Forwarded-For': randomAddress() }),
  page: async ({ page, allowedErrors }, use) => {
    const problems: string[] = [];
    page.on('pageerror', (error) => problems.push(`exception: ${error.message}`));
    page.on('console', (message) => {
      if (message.type() === 'error' && page.url().startsWith(baseURL)) problems.push(`console: ${message.text()} (${message.location().url})`);
    });
    // A page that is wider than the screen can be dragged sideways on a phone,
    // even when it is only for a moment. Reported like any other error.
    await page.addInitScript(() => {
      const seen = new Set<string>();
      setInterval(() => {
        const width = document.documentElement.clientWidth;
        if (document.documentElement.scrollWidth <= width) return;
        const right = (e: Element) => e.getBoundingClientRect().right;
        // The one that sticks out furthest; of several, the innermost. Fixed bars
        // only follow the width of the page, and what scrolls in a box is fine.
        const wide = [...document.body.querySelectorAll<HTMLElement>('*')].filter((e) => !e.closest('.fixed, .overflow-x-auto')).reduce((a, b) => (right(b) >= right(a) ? b : a));
        const name = `${location.pathname}: ${wide?.tagName} "${wide?.innerText?.slice(0, 40)}" ${wide?.className}`;
        if (!seen.has(name)) console.error(`wider than the screen: ${name}`);
        seen.add(name);
      }, 100);
    });
    await use(page);
    expect(problems.filter((p) => !allowedErrors.some((a) => a.test(p)))).toEqual([]);
  }
});
export { expect };

export async function signIn(page: Page, { email, password }: Pick<Person, 'email' | 'password'>, next = '/') {
  await page.goto(`/login?next=${encodeURIComponent(next)}`);
  await page.getByLabel('Email').fill(email);
  await page.getByLabel('Kata sandi', { exact: true }).fill(password);
  await page.getByRole('main').getByRole('button', { name: 'Masuk', exact: true }).click();
  await expect(page).toHaveURL(baseURL + next);
}

/** Opens a day with free times in the booking calendar and takes the nth of them. */
export async function pickTime(page: Page | ReturnType<Page['locator']>, day = 2, nth = 0): Promise<string> {
  const calendar = page.getByRole('grid');
  const days = calendar.getByRole('button', { disabled: false });
  await expect(days.first()).toBeVisible();
  const wanted = Math.min(day, (await days.count()) - 1);
  await days.nth(wanted).click();
  const slot = page.locator('label:has(input[name="slot"])').nth(nth);
  await expect(slot).toBeVisible();
  const time = (await slot.innerText()).trim();
  await slot.click();
  return time;
}
