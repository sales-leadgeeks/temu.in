import { screen, waitFor, within } from '@testing-library/react';
import { asUser, open } from '@/test/render';
import { answer, failure } from '@/test/server';

function accountPage() {
  answer('get', '/features', { google_sign_in: true, whatsapp_reminders: false });
  answer('get', '/me/calendar-feeds', { calendar_feeds: [] });
  return open('/account');
}

describe('deleting an account', () => {
  it('needs the password, and explains a refusal', async () => {
    asUser();
    const { user, path } = accountPage();
    let refused = true;
    const calls = answer('delete', '/me', () => (refused ? failure('open_balance', 409) : new Response(null, { status: 204 })));
    await user.click(await screen.findByRole('button', { name: 'Hapus akun' }));
    const dialog = screen.getByRole('dialog');
    const confirm = within(dialog).getByRole('button', { name: 'Hapus akun saya' });
    expect(confirm).toBeDisabled();
    await user.type(within(dialog).getByLabelText('Kata sandi saat ini'), 'lampu-kuning-42');
    await user.click(confirm);
    expect(await within(dialog).findByText(/masih punya saldo atau utang/)).toBeInTheDocument();
    refused = false;
    answer('get', '/categories', { categories: [] });
    answer('get', '/providers', { providers: [], pagination: { page: 1, limit: 6, total: 0 } });
    await user.click(confirm);
    await waitFor(() => expect(path()).toBe('/'));
    expect(calls.at(-1)?.body).toEqual({ password: 'lampu-kuning-42' });
  });

  it('shows people without a password how to get one', async () => {
    asUser({ has_password: false, google_linked: true });
    const { user } = accountPage();
    await user.click(await screen.findByRole('button', { name: 'Hapus akun' }));
    const dialog = screen.getByRole('dialog');
    expect(within(dialog).queryByLabelText('Kata sandi saat ini')).not.toBeInTheDocument();
    expect(within(dialog).getByRole('link')).toHaveAttribute('href', '/account/security');
  });
});
