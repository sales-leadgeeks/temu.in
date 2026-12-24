import { lanes } from './calendar-page';

const at = (id: number, start_time: string, end_time: string) => ({ id, start_time, end_time });

it('puts appointments side by side only when they overlap', () => {
  const places = lanes([at(1, '09:00', '10:00'), at(2, '09:30', '10:30'), at(3, '10:00', '11:00'), at(4, '11:00', '12:00'), at(5, '23:00', '24:00')]);
  expect(Object.fromEntries(places)).toEqual({
    1: { lane: 0, of: 2 },
    2: { lane: 1, of: 2 },
    3: { lane: 0, of: 2 }, // the first lane is free again
    4: { lane: 0, of: 1 },
    5: { lane: 0, of: 1 }
  });
});
