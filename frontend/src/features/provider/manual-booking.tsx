import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { z } from 'zod';
import { api, type Schemas } from '@/api/client';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import { ErrorAlert } from '@/components/ui/feedback';
import { Field, Input, Select, Textarea, TimeSelect } from '@/components/ui/form';
import { useDuration } from '@/lib/duration';
import { applyServerErrors, optionalPhone, optionalText, requiredText, useFieldError, useZodForm } from '@/lib/forms';
import { rupiah, today } from '@/lib/format';
import { refreshPaths } from '@/lib/query';
import { useProvider } from './shared';
import { useTeam } from './use-team';

const schema = z.object({
  service_id: z.string().min(1, 'required'),
  staff_id: z.string(),
  date: z.string().min(1, 'required'),
  start_time: z.string().min(1, 'required'),
  customer_name: requiredText(),
  customer_phone: optionalPhone,
  price: z.string().regex(/^\d{0,8}$/, 'price'),
  notes: optionalText(1000)
});

/** Enters an appointment made by phone or at the counter. */
export function ManualBookingDialog({ open, onClose, date }: { open: boolean; onClose: () => void; date?: string }) {
  const { t } = useTranslation();
  return (
    <Dialog open={open} onClose={onClose} title={t('provider.manualTitle')} description={t('provider.manualBody')}>
      {open && <ManualBookingForm onClose={onClose} date={date} />}
    </Dialog>
  );
}

function ManualBookingForm({ onClose, date }: { onClose: () => void; date?: string }) {
  const { t } = useTranslation();
  const provider = useProvider();
  const duration = useDuration();
  const fieldError = useFieldError();
  const services = api.useQuery('get', '/api/providers/{providerId}/services', { params: { path: { providerId: provider.id }, query: { limit: 100 } } });
  const form = useZodForm(schema, { service_id: '', staff_id: '', date: date ?? today(provider.timezone), start_time: '', customer_name: '', customer_phone: '', price: '', notes: '' });
  const create = api.useMutation('post', '/api/providers/{providerId}/bookings', {
    onSuccess: () => {
      toast.success(t('provider.manualSaved'));
      void refreshPaths('/api/providers/{providerId}');
      onClose();
    },
    onError: (error: unknown) => void applyServerErrors(error, form)
  });
  const { people, several, nameOf } = useTeam();
  const service = form.watch('service_id');
  const { errors } = form.formState;
  return (
    <form
      noValidate
      className="grid gap-4"
      onSubmit={form.handleSubmit(({ price, staff_id, ...values }) => {
        const body: Schemas['ManualBookingInput'] = { ...values, staff_id: staff_id || undefined, price: price === '' ? undefined : Number(price) };
        create.mutate({ params: { path: { providerId: provider.id } }, body });
      })}
    >
      <Field label={t('booking.service')} error={fieldError(errors.service_id)}>
        {(p) => (
          <Select
            {...p}
            {...form.register('service_id', {
              onChange: () => {
                // Somebody who does not do this service leaves the list below.
                const chosen = people.find((m) => m.id === form.getValues('staff_id'));
                if (chosen && !chosen.service_ids.includes(form.getValues('service_id'))) form.setValue('staff_id', '');
              }
            })}
          >
            <option value="">{t('provider.pickService')}</option>
            {services.data?.services.map((s) => (
              <option key={s.id} value={s.id}>
                {`${s.name} (${duration(s.duration)}, ${rupiah(s.price)})`}
              </option>
            ))}
          </Select>
        )}
      </Field>
      {several && (
        <Field label={t('team.person')}>
          {(p) => (
            <Select {...p} {...form.register('staff_id')}>
              <option value="">{t('team.anyone')}</option>
              {people
                .filter((m) => m.is_active && (!service || m.service_ids.includes(service)))
                .map((m) => (
                  <option key={m.id} value={m.id}>
                    {nameOf(m)}
                  </option>
                ))}
            </Select>
          )}
        </Field>
      )}
      <div className="grid grid-cols-2 gap-4">
        <Field label={t('booking.date')} error={fieldError(errors.date)}>
          {(p) => <Input {...p} type="date" min={today(provider.timezone)} {...form.register('date')} />}
        </Field>
        <Field label={t('provider.startTime', { zone: provider.timezone_label })} error={fieldError(errors.start_time)}>
          {(p) => <TimeSelect {...p} step={5} {...form.register('start_time')} value={form.watch('start_time')} />}
        </Field>
      </div>
      <Field label={t('provider.customerName')} error={fieldError(errors.customer_name)}>
        {(p) => <Input {...p} {...form.register('customer_name')} />}
      </Field>
      <Field label={t('booking.phone')} optional error={fieldError(errors.customer_phone)}>
        {(p) => <Input {...p} type="tel" {...form.register('customer_phone')} />}
      </Field>
      <Field label={t('provider.priceOverride')} optional hint={t('provider.priceOverrideHint')} error={fieldError(errors.price)}>
        {(p) => <Input {...p} inputMode="numeric" {...form.register('price')} />}
      </Field>
      <Field label={t('booking.notes')} optional error={fieldError(errors.notes)}>
        {(p) => <Textarea {...p} {...form.register('notes')} />}
      </Field>
      <ErrorAlert error={create.error ?? services.error} />
      <Button type="submit" busy={create.isPending}>
        {t('provider.manualSubmit')}
      </Button>
    </form>
  );
}
