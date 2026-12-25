import { screen, waitFor, within } from '@testing-library/react';
import { booking, day, provider } from '@/test/data';
import { asUser, open } from '@/test/render';
import { answer, failure } from '@/test/server';
import * as payment from './payment';

const [paid, free] = provider.services;
const slot = (start: string, end: string) => ({ date: day(3), start_time: start, end_time: end });

function calendar(slots = [slot('09:00', '10:00'), slot('10:00', '11:00')]) {
  answer('get', '/providers/salon-melati', { provider });
  answer('get', '/providers/:id/availability/days', ({ url }) => {
    const from = url.searchParams.get('from')!;
    const days = Array.from({ length: 28 }, (_, i) => new Date(Date.parse(from) + i * 86_400_000).toISOString().slice(0, 10)).filter((d) => d <= url.searchParams.get('to')!);
    return { provider_id: provider.id, timezone: provider.timezone, timezone_label: 'WIB', days: days.map((date) => ({ date, free_slots: date === day(3) ? 2 : 0 })) };
  });
  return answer('get', '/providers/:id/availability', () => ({ date: day(3), provider_id: provider.id, timezone: provider.timezone, timezone_label: 'WIB', slots }));
}

describe('booking', () => {
  it('keeps the choices of a guest while signing in', async () => {
    calendar();
    const { user, path } = open(`/p/salon-melati/book?service=${paid.id}&date=${day(3)}&time=10:00-11:00`);
    await user.type(await screen.findByLabelText('Atas nama'), 'Ani');
    await user.type(screen.getByLabelText(/Catatan/), 'Alergi amonia');
    await user.click(screen.getByRole('button', { name: 'Periksa booking' }));
    await user.click(await within(screen.getByRole('main')).findByRole('link', { name: 'Masuk' }));
    await waitFor(() => expect(path()).toBe(`/login?next=${encodeURIComponent(`/p/salon-melati/book?service=${paid.id}&date=${day(3)}&time=10%3A00-11%3A00`)}`));

    // Back with an account: everything is there and only the confirmation is left.
    asUser();
    await waitFor(() => expect(path()).toContain('/p/salon-melati/book'));
    expect(await screen.findByRole('button', { name: 'Booking dan bayar Rp150.000' })).toBeInTheDocument();
    expect(screen.getByText('Ani')).toBeInTheDocument();
    expect(screen.getByText('Alergi amonia')).toBeInTheDocument();
  });

  it('sends the booking once, with a key, and opens the payment page', async () => {
    asUser();
    calendar();
    const leave = vi.spyOn(payment, 'openPayment').mockImplementation(() => undefined);
    const pending = booking({ status: 'pending', payment_status: 'pending', payment: { order_id: 'o', status: 'pending', amount: 150000, currency: 'IDR', redirect_url: 'https://pay.example/x' } });
    const calls = answer('post', '/bookings', { booking: pending }, 201);
    const { user } = open(`/p/salon-melati/book?service=${paid.id}&date=${day(3)}&time=10:00-11:00`);
    await user.click(await screen.findByRole('button', { name: 'Periksa booking' }));
    const pay = await screen.findByRole('button', { name: 'Booking dan bayar Rp150.000' });
    await user.dblClick(pay);
    await waitFor(() => expect(leave).toHaveBeenCalledWith('https://pay.example/x'));
    expect(calls).toHaveLength(1);
    expect(calls[0].body).toMatchObject({ provider_id: provider.id, service_id: paid.id, customer_name: 'Budi Santoso', slot: slot('10:00', '11:00') });
    expect(calls[0].headers.get('Idempotency-Key')).toMatch(/^[0-9a-f-]{36}$/);
    leave.mockRestore();
  });

  it('repeats a failed request with the same key, and a changed one with a new key', async () => {
    asUser();
    calendar();
    const calls = answer('post', '/bookings', () => failure('payment_unavailable', 503));
    const { user } = open(`/p/salon-melati/book?service=${paid.id}&date=${day(3)}&time=10:00-11:00`);
    await user.click(await screen.findByRole('button', { name: 'Periksa booking' }));
    const pay = () => screen.findByRole('button', { name: 'Booking dan bayar Rp150.000' });
    await user.click(await pay());
    expect(await screen.findByRole('alert')).toHaveTextContent('Tidak ada uang yang ditarik');
    await user.click(await pay());
    await waitFor(() => expect(calls).toHaveLength(2));
    await user.click(screen.getByRole('button', { name: 'Ubah Data Anda' }));
    await user.type(screen.getByLabelText(/Catatan/), 'Baru');
    await user.click(screen.getByRole('button', { name: 'Periksa booking' }));
    await user.click(await pay());
    await waitFor(() => expect(calls).toHaveLength(3));
    const keys = calls.map((c) => c.headers.get('Idempotency-Key'));
    expect(keys[1]).toBe(keys[0]);
    expect(keys[2]).not.toBe(keys[0]);
  });

  it('returns to the calendar when the time was taken', async () => {
    asUser();
    const requests = calendar();
    answer('post', '/bookings', () => failure('slot_taken', 409));
    const { user, path } = open(`/p/salon-melati/book?service=${free.id}&date=${day(3)}&time=10:00-10:30`);
    await user.click(await screen.findByRole('button', { name: 'Periksa booking' }));
    await user.click(await screen.findByRole('button', { name: 'Konfirmasi booking' }));
    expect(await screen.findByText('Waktu itu baru saja diambil orang lain. Pilih waktu lain.')).toBeInTheDocument();
    expect(path()).not.toContain('time=');
    await user.click(await screen.findByRole('button', { name: '09:00' }));
    expect(await screen.findByRole('button', { name: 'Konfirmasi booking' })).toBeInTheDocument();
    expect(requests.length).toBeGreaterThan(0);
  });

  it('asks an unverified customer to verify instead of failing', async () => {
    asUser({ is_verified: false });
    calendar();
    const { user } = open(`/p/salon-melati/book?service=${free.id}&date=${day(3)}&time=10:00-10:30`);
    await user.click(await screen.findByRole('button', { name: 'Periksa booking' }));
    expect(await screen.findByText('Verifikasi email Anda dulu')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Konfirmasi booking' })).not.toBeInTheDocument();
  });

  it('lets only days with free times be chosen', async () => {
    asUser();
    calendar();
    const { user } = open(`/p/salon-melati/book?service=${free.id}`);
    const grid = await screen.findByRole('grid');
    if (day(3).slice(0, 7) !== day(0).slice(0, 7)) await user.click(screen.getByRole('button', { name: 'Bulan berikutnya' }));
    await waitFor(() => expect(within(screen.getByRole('grid')).getAllByRole('button').filter((b) => !b.hasAttribute('disabled'))).toHaveLength(1));
    expect(grid).toBeDefined();
  });
});

describe('booking with a team', () => {
  const [ani, cici] = [
    { id: '7d3c2f6e-1d2a-4c55-9a8e-0000000000a1', name: 'Ani', service_ids: [paid.id, free.id] },
    { id: '7d3c2f6e-1d2a-4c55-9a8e-0000000000a2', name: 'Cici', service_ids: [free.id] }
  ];

  it('asks for the person only when there is a choice, and shows their times', async () => {
    asUser();
    const times = calendar();
    answer('get', '/providers/salon-melati', { provider: { ...provider, staff: [ani, cici] } });
    const calls = answer('post', '/bookings', { booking: booking({ price: 0, staff_id: cici.id, staff_name: 'Cici' }) }, 201);
    answer('get', '/bookings/12', { booking: booking({ price: 0, staff_id: cici.id, staff_name: 'Cici' }) });
    const { user, path } = open(`/p/salon-melati/book?service=${free.id}&date=${day(3)}`);
    await user.click(await screen.findByRole('radio', { name: 'Cici' }));
    expect(path()).toContain(`with=${cici.id}`);
    await waitFor(() => expect(times.at(-1)?.url.searchParams.get('staff_id')).toBe(cici.id));
    await user.click(await screen.findByRole('button', { name: '10:00' }));
    await user.click(await screen.findByRole('button', { name: 'Periksa booking' }));
    await user.click(await screen.findByRole('button', { name: 'Konfirmasi booking' }));
    await waitFor(() => expect(calls[0]?.body).toMatchObject({ staff_id: cici.id }));
    // The form shows the name too, so first wait for the booking page.
    await waitFor(() => expect(path()).toBe('/bookings/12'));
    expect(await screen.findByText('Cici')).toBeInTheDocument();
  });

  it('never replaces the chosen person without asking', async () => {
    asUser();
    calendar();
    // Cici no longer does this service.
    answer('get', '/providers/salon-melati', { provider: { ...provider, staff: [ani, cici] } });
    const { path } = open(`/p/salon-melati/book?service=${paid.id}&date=${day(3)}&time=10:00-11:00&with=${cici.id}`);
    expect(await screen.findByText('Orang yang Anda pilih tidak lagi tersedia')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Periksa booking' })).not.toBeInTheDocument();
    expect(path()).toContain('with=');
  });

  it('does not ask when only one person does the service', async () => {
    asUser();
    calendar();
    answer('get', '/providers/salon-melati', { provider: { ...provider, staff: [ani, cici] } });
    open(`/p/salon-melati/book?service=${paid.id}`);
    expect(await screen.findByRole('grid')).toBeInTheDocument();
    expect(screen.queryByRole('radio', { name: 'Cici' })).not.toBeInTheDocument();
  });
});

describe('a booking', () => {
  const show = (b = booking()) => {
    asUser();
    answer('get', '/bookings/12', { booking: b });
    return open('/bookings/12');
  };

  it('says how much comes back before it is cancelled', async () => {
    const { user } = show();
    const cancelled = booking({ status: 'cancelled', payment_status: 'refund_pending', cancelled_by: 'customer', refund: { status: 'pending', amount: 150000 } });
    const calls = answer('post', '/bookings/12/cancel', { booking: { ...cancelled, terms: { ...cancelled.terms, can_cancel: false, can_reschedule: false } } });
    await user.click(await screen.findByRole('button', { name: 'Batalkan booking' }));
    const dialog = screen.getByRole('dialog');
    expect(dialog).toHaveTextContent('Rp150.000 dikembalikan penuh');
    await user.type(within(dialog).getByLabelText(/Alasan/), 'Sakit');
    await user.click(within(dialog).getByRole('button', { name: 'Ya, batalkan' }));
    expect(await screen.findByText('Rp150.000 sedang dikembalikan')).toBeInTheDocument();
    expect(calls[0].body).toEqual({ reason: 'Sakit', scope: 'one' });
    expect(screen.queryByRole('button', { name: 'Batalkan booking' })).not.toBeInTheDocument();
  });

  it('warns that nothing comes back after the deadline', async () => {
    const late = booking();
    const { user } = show({ ...late, terms: { ...late.terms, refund_amount: 0, can_reschedule: false } });
    expect(await screen.findByText(/Batas untuk memindah jadwal atau mendapat pengembalian sudah lewat/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Pindah jadwal' })).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Batalkan booking' }));
    expect(screen.getByRole('dialog')).toHaveTextContent('Rp150.000 tidak dikembalikan');
  });

  it.each([
    ['a declined payment', booking({ status: 'pending', payment_status: 'failed', expires_at: new Date(Date.now() + 600_000).toISOString(), payment: { order_id: 'o', status: 'failed', amount: 1, currency: 'IDR' } }), 'Pembayaran ditolak'],
    ['an expired hold', booking({ status: 'expired', payment_status: 'unpaid' }), 'Waktu pembayaran habis'],
    ['a manual refund', booking({ status: 'cancelled', payment_status: 'refund_pending', refund: { status: 'manual_required', amount: 150000 } }), 'Cara bayar Anda perlu transfer manual. Tim kami memprosesnya dan mengirim email begitu selesai.'],
    ['a finished refund', booking({ status: 'cancelled', payment_status: 'refunded', refund: { status: 'succeeded', amount: 150000 } }), 'Rp150.000 sudah dikembalikan']
  ])('explains %s', async (_, b, text) => {
    show(b);
    expect(await screen.findByText(text)).toBeInTheDocument();
  });

  it('is reviewed once it is completed', async () => {
    const done = booking({ status: 'completed' });
    const { user } = show({ ...done, terms: { ...done.terms, can_cancel: false, can_reschedule: false, can_review: true } });
    const calls = answer('post', '/bookings/12/review', { review: {} }, 201);
    expect(await screen.findByRole('button', { name: 'Kirim ulasan' })).toBeDisabled();
    await user.click(screen.getByRole('radio', { name: '4 dari 5 bintang' }));
    await user.type(screen.getByLabelText(/Ceritakan/), 'Bagus');
    await user.click(screen.getByRole('button', { name: 'Kirim ulasan' }));
    await waitFor(() => expect(calls[0]?.body).toEqual({ rating: 4, comment: 'Bagus' }));
  });
});

describe('returning from the payment page', () => {
  it('believes the server, not the address', async () => {
    asUser();
    const pending = booking({ status: 'pending', payment_status: 'pending', expires_at: new Date(Date.now() + 600_000).toISOString() });
    let state = pending;
    answer('get', '/bookings/12', () => ({ booking: state }));
    let checks = 0;
    answer('post', '/bookings/12/payment/refresh', () => {
      if (++checks === 2) state = booking();
      return { booking: state };
    });
    const { path } = open('/bookings/12/payment?order_id=o&transaction_status=settlement');
    expect(await screen.findByRole('heading', { name: 'Memeriksa pembayaran Anda' })).toBeInTheDocument();
    expect(screen.queryByText('Booking Anda terkonfirmasi')).not.toBeInTheDocument();
    expect(await screen.findByText('Booking Anda terkonfirmasi', undefined, { timeout: 8000 })).toBeInTheDocument();
    expect(path()).toBe('/bookings/12');
    expect(checks).toBe(2);
  });
});

describe('a promo code', () => {
  it('shows the new price before booking, and is sent with it', async () => {
    asUser();
    calendar();
    const leave = vi.spyOn(payment, 'openPayment').mockImplementation(() => undefined);
    const checks = answer('post', '/promo-codes/check', ({ body }) =>
      (body as { code: string }).code === 'HEMAT' ? { code: 'HEMAT', discount: 50000, price: 100000 } : failure('promo_invalid', 409)
    );
    const calls = answer('post', '/bookings', { booking: booking({ status: 'pending', payment_status: 'pending', price: 100000, discount: 50000 }) }, 201);
    const { user } = open(`/p/salon-melati/book?service=${paid.id}&date=${day(3)}&time=10:00-11:00`);
    await user.click(await screen.findByRole('button', { name: 'Periksa booking' }));
    await user.click(await screen.findByRole('button', { name: 'Punya kode promo?' }));
    await user.type(screen.getByLabelText('Kode promo'), 'SALAH{Enter}');
    expect(await screen.findByRole('alert')).toHaveTextContent('Kode ini tidak berlaku di sini.');
    await user.clear(screen.getByLabelText('Kode promo'));
    await user.type(screen.getByLabelText('Kode promo'), 'HEMAT{Enter}');
    await user.click(await screen.findByRole('button', { name: 'Booking dan bayar Rp100.000' }));
    await waitFor(() => expect(calls).toHaveLength(1));
    expect(checks[1].body).toEqual({ provider_id: provider.id, service_id: paid.id, code: 'HEMAT' });
    expect(calls[0].body).toMatchObject({ promo_code: 'HEMAT' });
    leave.mockRestore();
  });
});

describe('paying again', () => {
  const declined = () => booking({ status: 'pending', payment_status: 'failed', expires_at: new Date(Date.now() + 600_000).toISOString(), payment: { order_id: 'o', status: 'failed', amount: 150000, currency: 'IDR' } });

  it('opens a new payment page', async () => {
    asUser();
    answer('get', '/bookings/12', { booking: declined() });
    const leave = vi.spyOn(payment, 'openPayment').mockImplementation(() => undefined);
    const again = declined();
    answer('post', '/bookings/12/pay', { booking: { ...again, payment: { ...again.payment!, status: 'pending', redirect_url: 'https://pay.example/2' } } });
    const { user } = open('/bookings/12');
    await user.click(await screen.findByRole('button', { name: 'Bayar lagi' }));
    await waitFor(() => expect(leave).toHaveBeenCalledWith('https://pay.example/2'));
    leave.mockRestore();
  });

  it('shows what happened when the time ran out meanwhile', async () => {
    asUser();
    let state = declined();
    answer('get', '/bookings/12', () => ({ booking: state }));
    answer('post', '/bookings/12/pay', () => {
      state = booking({ status: 'expired', payment_status: 'unpaid' });
      return failure('hold_expired', 409);
    });
    const { user } = open('/bookings/12');
    await user.click(await screen.findByRole('button', { name: 'Bayar lagi' }));
    expect(await screen.findByText('Waktu pembayaran habis')).toBeInTheDocument();
  });
});

describe('moving a booking', () => {
  it('offers the free times of its person and sends the chosen one', async () => {
    asUser();
    calendar();
    answer('get', '/bookings/12', { booking: booking() });
    answer('get', `/providers/${provider.id}`, { provider });
    answer('get', '/bookings/12/days', ({ url }) => {
      const from = url.searchParams.get('from')!;
      const days = Array.from({ length: 28 }, (_, i) => new Date(Date.parse(from) + i * 86_400_000).toISOString().slice(0, 10)).filter((d) => d <= url.searchParams.get('to')!);
      return { provider_id: provider.id, timezone: provider.timezone, timezone_label: 'WIB', days: days.map((date) => ({ date, free_slots: date === day(3) ? 1 : 0 })) };
    });
    answer('get', '/bookings/12/slots', { date: day(3), provider_id: provider.id, timezone: provider.timezone, timezone_label: 'WIB', slots: [slot('13:00', '14:00')] });
    const moved = answer('put', '/bookings/12', { booking: booking({ booking_date: day(3), start_time: '13:00', end_time: '14:00' }) });
    const { user } = open('/bookings/12');
    await user.click(await screen.findByRole('button', { name: 'Pindah jadwal' }));
    const dialog = await screen.findByRole('dialog');
    await within(dialog).findByRole('grid');
    if (day(3).slice(0, 7) !== day(0).slice(0, 7)) await user.click(within(dialog).getByRole('button', { name: 'Bulan berikutnya' }));
    const open3 = () => within(within(dialog).getByRole('grid')).getAllByRole('button').filter((b) => !b.hasAttribute('disabled'));
    await waitFor(() => expect(open3()).toHaveLength(1));
    await user.click(open3()[0]);
    await user.click(await within(dialog).findByRole('button', { name: /13[.:]00/ }));
    await user.click(within(dialog).getByRole('button', { name: /^Pindah ke/ }));
    await waitFor(() => expect(moved[0]?.body).toEqual({ slot: slot('13:00', '14:00'), scope: 'one' }));
    expect(await screen.findByText(/13[.:]00–14[.:]00/)).toBeInTheDocument();
  });
});
