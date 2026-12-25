import { Eye, EyeOff } from 'lucide-react';
import { Switch as RadixSwitch } from 'radix-ui';
import { useId, useState, type ComponentProps, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { Dot, Mark } from './mark';

// A line of the form to write on. What is written is in pen.
export const control = [
  'block w-full min-h-12 rounded-t-control border-b-2 border-rule-strong bg-field px-3 py-2 text-[1.0625rem] text-pen',
  'placeholder:text-soft hover:border-print focus:border-pen',
  'transition-[border-color] duration-(--t-tap)',
  'disabled:border-rule disabled:bg-transparent disabled:text-soft aria-invalid:border-num'
].join(' ');

interface FieldProps {
  label: ReactNode;
  hint?: ReactNode;
  /** The message to show; an empty value means the field is fine. */
  error?: string;
  optional?: boolean;
  className?: string;
  children: (props: { id: string; 'aria-describedby'?: string; 'aria-invalid'?: true }) => ReactNode;
}

/** Ties a label, a hint and an error message to one control. */
export function Field({ label, hint, error, optional, className, children }: FieldProps) {
  const { t } = useTranslation();
  const id = useId();
  const described = [hint && `${id}-hint`, error && `${id}-error`].filter(Boolean).join(' ');
  return (
    <div className={cn('grid content-start gap-1', className)}>
      <label htmlFor={id} className="type-label">
        {label}
        {optional && <span className="font-normal text-soft"> ({t('common.optional')})</span>}
      </label>
      {children({ id, 'aria-describedby': described || undefined, 'aria-invalid': error ? true : undefined })}
      {error && (
        <p id={`${id}-error`} className="arrives type-small pt-0.5 font-bold text-num">
          {error}
        </p>
      )}
      {hint && (
        <p id={`${id}-hint`} className="pt-0.5 type-small text-soft">
          {hint}
        </p>
      )}
    </div>
  );
}

export function Input({ className, ...props }: ComponentProps<'input'>) {
  return <input className={cn(control, className)} {...props} />;
}

export function Textarea({ className, ...props }: ComponentProps<'textarea'>) {
  return <textarea className={cn(control, 'min-h-28', className)} {...props} />;
}

export function Select({ className, ...props }: ComponentProps<'select'>) {
  return <select className={cn(control, 'pr-8', className)} {...props} />;
}

/**
 * A time of the day, always written with 24 hours. The browser's own time field
 * follows the language of the device and may hide whether it means morning or
 * evening.
 */
export function TimeSelect({ value, step = 15, endOfDay, ...props }: Omit<ComponentProps<'select'>, 'value'> & { value: string; step?: number; endOfDay?: boolean }) {
  const times = Array.from({ length: (24 * 60) / step }, (_, i) => `${String(Math.floor((i * step) / 60)).padStart(2, '0')}:${String((i * step) % 60).padStart(2, '0')}`);
  if (endOfDay) times.push('24:00');
  if (value && !times.includes(value)) times.push(value);
  return (
    <Select value={value} {...props}>
      <option value="">--:--</option>
      {times.sort().map((time) => (
        <option key={time}>{time}</option>
      ))}
    </Select>
  );
}

export function PasswordInput(props: ComponentProps<'input'>) {
  const { t } = useTranslation();
  const [visible, setVisible] = useState(false);
  return (
    <div className="relative">
      <Input {...props} type={visible ? 'text' : 'password'} className="pr-12" />
      <button
        type="button"
        onClick={() => setVisible((v) => !v)}
        aria-label={visible ? t('common.hidePassword') : t('common.showPassword')}
        className="absolute inset-y-0 right-0 grid w-12 place-items-center text-soft hover:text-ink"
      >
        {visible ? <EyeOff className="size-5" aria-hidden /> : <Eye className="size-5" aria-hidden />}
      </button>
    </div>
  );
}

/** The browser's own control stays on top, invisible, so it works everywhere a checkbox does. */
export function Checkbox({ label, className, type = 'checkbox', onChange, ...props }: Omit<ComponentProps<'input'>, 'type'> & { label: ReactNode; type?: 'checkbox' | 'radio' }) {
  const [touched, setTouched] = useState(false);
  return (
    <label className={cn('group flex min-h-11 items-center gap-3 has-disabled:text-soft', className)}>
      <span className="relative grid size-5.5 shrink-0 place-items-center text-rule-strong has-checked:text-pen has-focus-visible:outline-3 has-focus-visible:outline-offset-2 has-focus-visible:outline-pen">
        <input
          type={type}
          className="peer absolute inset-0 size-full opacity-0"
          onChange={(event) => {
            setTouched(true);
            return onChange?.(event);
          }}
          {...props}
        />
        {type === 'radio' ? (
          <>
            <Dot on={false} className="size-full peer-checked:hidden" />
            <Dot on className="hidden size-full peer-checked:block" />
          </>
        ) : (
          <>
            <Mark kind="empty" className="size-full peer-checked:hidden" />
            <Mark kind="tick" drawn={touched} className="hidden size-full peer-checked:block" />
          </>
        )}
      </span>
      <span>{label}</span>
    </label>
  );
}

interface SwitchRowProps {
  label: ReactNode;
  hint?: ReactNode;
  checked: boolean;
  disabled?: boolean;
  onChange: (checked: boolean) => void;
}

/** A line of the form with yes or no at the end. */
export function SwitchRow({ label, hint, checked, disabled, onChange }: SwitchRowProps) {
  const id = useId();
  return (
    <div className="flex items-start justify-between gap-6 border-b py-3.5 last:border-0">
      <div>
        <label htmlFor={id} className="font-bold">
          {label}
        </label>
        {hint && (
          <p id={`${id}-hint`} className="type-small text-soft">
            {hint}
          </p>
        )}
      </div>
      <RadixSwitch.Root
        id={id}
        checked={checked}
        disabled={disabled}
        onCheckedChange={onChange}
        aria-describedby={hint ? `${id}-hint` : undefined}
        className="group mt-0.5 h-7 w-13 shrink-0 rounded-control border-[1.5px] border-rule-strong bg-field p-[3px] transition-colors duration-(--t-state) data-[state=checked]:border-pen data-[state=checked]:bg-pen disabled:opacity-55"
      >
        <RadixSwitch.Thumb className="grid h-full w-5.5 place-items-center rounded-[1px] bg-rule-strong transition-transform duration-(--t-state) ease-travel data-[state=checked]:translate-x-[1.375rem] data-[state=checked]:bg-on-pen" />
      </RadixSwitch.Root>
    </div>
  );
}

/** One of several, as boxes in a row that share their edges. */
export function ChoiceRow({ children, className }: { children: ReactNode; className?: string }) {
  return <div className={cn('flex flex-wrap pt-px pl-px', className)}>{children}</div>;
}

export const choice =
  '-mt-px -ml-px grid min-h-11 content-center border border-rule-strong px-4 py-1.5 font-bold hover:z-10 hover:border-print hover:bg-tint has-checked:z-10 has-checked:border-pen has-checked:bg-pen has-checked:text-on-pen aria-pressed:z-10 aria-pressed:border-pen aria-pressed:bg-pen aria-pressed:text-on-pen focus-visible:z-20 has-focus-visible:z-20 has-focus-visible:outline-3 has-focus-visible:outline-offset-2 has-focus-visible:outline-pen';
