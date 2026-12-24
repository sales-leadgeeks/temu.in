import type { ComponentProps } from 'react';
import { useTranslation } from 'react-i18next';
import { Select } from '@/components/ui/form';
import { useCities } from './category';

/** Every city by province. With `onlyUsed`, cities without a provider are left out. */
export function CitySelect({ onlyUsed, placeholder, value, ...props }: ComponentProps<'select'> & { onlyUsed?: boolean; placeholder: string }) {
  const { t } = useTranslation();
  const cities = useCities().filter((c) => !onlyUsed || c.provider_count > 0 || c.name === value);
  const provinces = [...new Set(cities.map((c) => c.province))].sort();
  const known = !value || cities.some((c) => c.name === value);
  return (
    <Select value={value} {...props}>
      <option value="">{placeholder}</option>
      {!known && <option value={value}>{value}</option>}
      {onlyUsed
        ? cities.map((c) => (
            <option key={c.name} value={c.name}>
              {t('discovery.cityCount', { city: c.name, count: c.provider_count })}
            </option>
          ))
        : provinces.map((province) => (
            <optgroup key={province} label={province}>
              {cities
                .filter((c) => c.province === province)
                .map((c) => (
                  <option key={c.name} value={c.name}>
                    {c.name}
                  </option>
                ))}
            </optgroup>
          ))}
    </Select>
  );
}
