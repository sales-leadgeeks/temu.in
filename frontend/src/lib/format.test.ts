import { addDays, formatDate, formatDeadline, rupiah, today, percent } from './format';
import { changeLanguage } from './i18n';

afterEach(() => changeLanguage('id'));

it('writes rupiah the Indonesian way in both languages', async () => {
  expect(rupiah(1500000)).toBe('Rp1.500.000');
  expect(rupiah(-20000)).toBe('-Rp20.000');
  await changeLanguage('en');
  expect(rupiah(1500000)).toBe('Rp1.500.000');
});

it('knows the date on the wall of the provider', () => {
  const lateInUtc = new Date('2030-01-06T23:30:00Z');
  expect(today('Asia/Jakarta', lateInUtc)).toBe('2030-01-07');
  expect(today('Asia/Jayapura', new Date('2030-01-06T14:59:00Z'))).toBe('2030-01-06');
  expect(today('Asia/Jayapura', new Date('2030-01-06T15:00:00Z'))).toBe('2030-01-07');
});

it('never shifts a calendar date, whatever the zone of the reader', async () => {
  expect(formatDate('2030-08-17', 'full')).toBe('Sabtu, 17 Agustus 2030');
  await changeLanguage('en');
  expect(formatDate('2030-08-17', 'full')).toBe('Saturday, 17 August 2030');
  expect(addDays('2028-02-28', 1)).toBe('2028-02-29');
  expect(addDays('2030-01-01', -1)).toBe('2029-12-31');
});

it('shows deadlines on the clock of the provider', () => {
  expect(formatDeadline('2030-01-07T00:00:00Z', 'Asia/Jayapura')).toMatch(/Senin, 7 Januari.*09\.00/);
});

it('shows fees exactly, without pointless zeros', () => {
  expect([0, 2.5, 2.25].map(percent)).toEqual(['0%', '2,5%', '2,25%']);
});
