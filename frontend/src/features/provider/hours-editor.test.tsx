import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HoursEditor } from './hours-editor';

const monday = { day_of_week: 1, start_time: '09:00', end_time: '12:00' };

function edit(initial = [monday]) {
  const onSave = vi.fn();
  render(<HoursEditor initial={initial} busy={false} onSave={onSave} />);
  return { user: userEvent.setup(), onSave, day: (name: string) => within(screen.getByRole('heading', { name }).closest('li')!), save: screen.getByRole('button', { name: 'Simpan' }) };
}

it('saves the whole week, with midnight as the end of the day', async () => {
  const { user, onSave, day, save } = edit();
  expect(save).toBeDisabled();
  await user.selectOptions(day('Senin').getByLabelText('Senin, jam tutup'), '24:00');
  await user.click(day('Minggu').getByRole('button', { name: /Tambah jam/ }));
  await user.click(save);
  expect(onSave).toHaveBeenCalledWith([
    { ...monday, end_time: '24:00' },
    { day_of_week: 0, start_time: '09:00', end_time: '17:00' }
  ]);
});

it('refuses hours that make no sense and says why', async () => {
  const { user, day, save } = edit();
  await user.selectOptions(day('Senin').getByLabelText('Senin, jam tutup'), '08:00');
  expect(day('Senin').getByRole('alert')).toBeInTheDocument();
  expect(save).toBeDisabled();
  await user.selectOptions(day('Senin').getByLabelText('Senin, jam tutup'), '12:00');
  await user.click(day('Senin').getByRole('button', { name: /Tambah jam/ }));
  await user.selectOptions(day('Senin').getAllByLabelText('Senin, jam buka')[1], '11:00');
  await user.selectOptions(day('Senin').getAllByLabelText('Senin, jam tutup')[1], '15:00');
  expect(day('Senin').getByRole('alert')).toBeInTheDocument();
  expect(save).toBeDisabled();
});

it('copies Monday to the other working days only', async () => {
  const { user, onSave, save } = edit([monday, { day_of_week: 3, start_time: '10:00', end_time: '11:00' }, { day_of_week: 6, start_time: '10:00', end_time: '11:00' }]);
  await user.click(screen.getByRole('button', { name: 'Salin Senin ke Selasa–Jumat' }));
  await user.click(save);
  const saved = (onSave.mock.calls[0][0] as (typeof monday)[]).map((w) => `${w.day_of_week} ${w.start_time}`).sort();
  expect(saved).toEqual(['1 09:00', '2 09:00', '3 09:00', '4 09:00', '5 09:00', '6 10:00']);
});
