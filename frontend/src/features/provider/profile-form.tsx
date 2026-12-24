import { useTranslation } from 'react-i18next';
import { z } from 'zod';
import type { Schemas } from '@/api/client';
import { Button } from '@/components/ui/button';
import { ErrorAlert } from '@/components/ui/feedback';
import { Field, Input, Select, Textarea } from '@/components/ui/form';
import { categoryName, useCategories, useCities } from '@/features/discovery/category';
import { CitySelect } from '@/features/discovery/city-select';
import { optionalText, phone, requiredText, useFieldError, useZodForm } from '@/lib/forms';

const schema = z.object({
  business_name: requiredText(),
  category: z.string().min(1, 'required'),
  description: optionalText(2000),
  address: requiredText(500),
  city: z.string().min(1, 'required'),
  phone,
  timezone: z.enum(['Asia/Jakarta', 'Asia/Makassar', 'Asia/Jayapura'])
});
export type ProfileValues = z.output<typeof schema>;

export const zones: [Schemas['Timezone'], string][] = [
  ['Asia/Jakarta', 'WIB'],
  ['Asia/Makassar', 'WITA'],
  ['Asia/Jayapura', 'WIT']
];

export function ProfileForm({ profile, submit, busy, error, onSubmit }: { profile?: Schemas['ProviderProfile']; submit: string; busy: boolean; error: unknown; onSubmit: (values: ProfileValues) => void }) {
  const { t } = useTranslation();
  const fieldError = useFieldError();
  const categories = useCategories();
  const cities = useCities();
  const form = useZodForm(schema, {
    business_name: profile?.business_name ?? '',
    category: profile?.category.slug ?? '',
    description: profile?.description ?? '',
    address: profile?.address ?? '',
    city: profile?.city ?? '',
    phone: profile?.phone ?? '',
    timezone: profile?.timezone ?? 'Asia/Jakarta'
  });
  const { errors } = form.formState;
  // eslint-disable-next-line react-hooks/incompatible-library -- watch() re-renders this component by design
  const city = form.watch('city');
  return (
    <form noValidate className="grid gap-4" onSubmit={form.handleSubmit(onSubmit)}>
      <Field label={t('provider.businessName')} error={fieldError(errors.business_name)}>
        {(p) => <Input {...p} autoComplete="organization" {...form.register('business_name')} />}
      </Field>
      <Field label={t('discovery.category')} error={fieldError(errors.category)}>
        {(p) => (
          <Select {...p} {...form.register('category')} value={form.watch('category')}>
            <option value="">{t('provider.pickCategory')}</option>
            {categories.map((c) => (
              <option key={c.slug} value={c.slug}>
                {categoryName(c)}
              </option>
            ))}
          </Select>
        )}
      </Field>
      <Field label={t('provider.description')} optional hint={t('provider.descriptionHint')} error={fieldError(errors.description)}>
        {(p) => <Textarea {...p} rows={4} maxLength={2000} {...form.register('description')} />}
      </Field>
      <Field label={t('provider.address')} hint={t('provider.addressHint')} error={fieldError(errors.address)}>
        {(p) => <Input {...p} autoComplete="street-address" {...form.register('address')} />}
      </Field>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('provider.city')} error={fieldError(errors.city)}>
          {(p) => (
            <CitySelect
              {...p}
              placeholder={t('provider.pickCity')}
              {...form.register('city', {
                onChange: (e: { target: { value: string } }) => {
                  const found = cities.find((c) => c.name === e.target.value);
                  if (found) form.setValue('timezone', found.timezone);
                }
              })}
              value={city}
            />
          )}
        </Field>
        <Field label={t('provider.timezone')} hint={t('provider.timezoneHint')}>
          {(p) => (
            <Select {...p} {...form.register('timezone')}>
              {zones.map(([zone, label]) => (
                <option key={zone} value={zone}>
                  {label}
                </option>
              ))}
            </Select>
          )}
        </Field>
      </div>
      <Field label={t('provider.phone')} hint={t('provider.phoneHint')} error={fieldError(errors.phone)}>
        {(p) => <Input {...p} type="tel" autoComplete="tel" {...form.register('phone')} />}
      </Field>
      <ErrorAlert error={error} />
      <Button type="submit" className="justify-self-start" busy={busy}>
        {submit}
      </Button>
    </form>
  );
}
