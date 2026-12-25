import { screen, waitFor, within } from '@testing-library/react';
import type { Schemas } from '@/api/client';
import { provider } from '@/test/data';
import { account, asUser, open } from '@/test/render';
import { answer, failure } from '@/test/server';

const page = { page: 1, limit: 20, total: 1 };

beforeEach(() => asUser({ role: 'admin' }));

it('closes a manual refund only with proof of the transfer', async () => {
  const refund: Schemas['AdminRefund'] = {
    id: 5,
    booking_id: 12,
    order_id: 'temu_1',
    payment_type: 'bank_transfer',
    amount: 150000,
    status: 'manual_required',
    reason: 'customer_cancelled',
    attempts: 1,
    customer_name: 'Budi',
    customer_email: 'budi@example.test',
    created_at: '2030-01-01T00:00:00Z'
  };
  answer('get', '/admin/refunds', ({ url }) => ({ refunds: url.searchParams.get('status') === 'manual_required' || !url.searchParams.get('status') ? [refund] : [], pagination: page }));
  const settled = answer('post', '/admin/refunds/5/settle', { refund: { ...refund, status: 'succeeded' } });
  const { user } = open('/admin/refunds');
  await user.click(await screen.findByRole('button', { name: 'Catat transfer' }));
  const dialog = screen.getByRole('dialog');
  const confirm = within(dialog).getByRole('button', { name: 'Catat transfer' });
  expect(confirm).toBeDisabled();
  await user.type(within(dialog).getByRole('textbox'), 'BCA 8812');
  await user.click(confirm);
  await waitFor(() => expect(settled[0]?.body).toEqual({ reference: 'BCA 8812' }));
});

it('rejects an application only with a reason the owner can read', async () => {
  const profile = { ...provider, status: 'pending', status_reason: '', is_active: true, created_at: '2030-01-01T00:00:00Z' };
  answer('get', `/admin/providers/${provider.id}`, { provider: profile, owner: { ...account, created_at: profile.created_at } });
  const decided = answer('post', `/admin/providers/${provider.id}/decision`, { provider: { ...profile, status: 'rejected' } });
  const { user } = open(`/admin/providers/${provider.id}`);
  await user.click(await screen.findByRole('button', { name: 'Tolak' }));
  const dialog = screen.getByRole('dialog');
  expect(within(dialog).getByRole('button', { name: 'Tolak' })).toBeDisabled();
  await user.type(within(dialog).getByRole('textbox'), 'Alamat tidak lengkap');
  await user.click(within(dialog).getByRole('button', { name: 'Tolak' }));
  await waitFor(() => expect(decided[0]?.body).toEqual({ decision: 'reject', reason: 'Alamat tidak lengkap' }));
});

it('shows a refused change instead of hiding it', async () => {
  answer('get', '/admin/users', { users: [{ ...account, id: 8, email: 'ani@example.test', name: 'Ani', created_at: '2030-01-01T00:00:00Z' }], pagination: page });
  answer('put', '/admin/users/8/role', () => failure('last_admin', 409));
  const { user } = open('/admin/users');
  await user.click(await screen.findByRole('button', { name: 'Jadikan admin' }));
  const dialog = screen.getByRole('dialog');
  await user.click(within(dialog).getAllByRole('button').at(-1)!);
  expect(await screen.findByRole('alert')).toBeInTheDocument();
});

it('records what became of a payout', async () => {
  const payout: Schemas['AdminPayout'] = { id: 3, provider_id: provider.id, business_name: 'Salon Melati', amount: 250000, status: 'pending', bank_name: 'BCA', account_holder: 'Sari', last4: '7890', account_number: '1234567890', note: '', created_at: '2030-01-01T00:00:00Z' };
  let state = payout;
  answer('get', '/admin/payouts', () => ({ payouts: [state], pagination: page }));
  const settle = (status: 'paid' | 'returned') => () => {
    state = { ...payout, status, account_number: undefined };
    return { payout: state };
  };
  const paid = answer('post', '/admin/payouts/3/paid', settle('paid'));
  const returned = answer('post', '/admin/payouts/3/returned', settle('returned'));
  const { user } = open('/admin/payouts');
  const note = async (button: string, text: string) => {
    await user.click(await screen.findByRole('button', { name: button }));
    const dialog = screen.getByRole('dialog');
    await user.type(within(dialog).getByRole('textbox'), text);
    await user.click(within(dialog).getByRole('button', { name: button }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
  };
  await note('Catat transfer', 'TRX-1');
  expect(paid[0].body).toEqual({ note: 'TRX-1' });
  await note('Dikembalikan bank', 'rekening tutup');
  expect(returned[0].body).toEqual({ note: 'rekening tutup' });
  await waitFor(() => expect(screen.queryByRole('button', { name: 'Dikembalikan bank' })).not.toBeInTheDocument());
});
