import type { ComponentProps } from 'react';
import { PersonPicker } from './person-picker';
import { SlotPicker } from './slot-picker';
import { JoinWaitlist } from './waitlist';

interface Props {
  people: ComponentProps<typeof PersonPicker>['people'];
  personId?: string;
  onPerson: (id: string) => void;
  picker: ComponentProps<typeof SlotPicker>;
  waitlist: ComponentProps<typeof JoinWaitlist>;
}

/** With whom, on which day, at what time, or a place on the waitlist. */
export default function TimeStep({ people, personId, onPerson, picker, waitlist }: Props) {
  return (
    <>
      {people.length > 1 && <PersonPicker people={people} value={personId ?? ''} onChange={onPerson} />}
      {/* Another service or person is another calendar. */}
      <SlotPicker key={`${waitlist.serviceId} ${personId}`} {...picker} />
      <JoinWaitlist {...waitlist} />
    </>
  );
}
