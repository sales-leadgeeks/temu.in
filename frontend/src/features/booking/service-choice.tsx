import { useTranslation } from 'react-i18next';
import type { Schemas } from '@/api/client';
import { useDuration } from '@/lib/duration';
import { rupiah } from '@/lib/format';

/** The services as a price list to choose from. */
export function ServiceChoice({ services, value, label, onChoose }: { services: Schemas['Service'][]; value?: string; label?: string; onChoose: (id: string) => void }) {
  const { t } = useTranslation();
  const duration = useDuration();
  return (
    <ul className="-mt-5" aria-label={label}>
      {services.map((s) => (
        <li key={s.id} className="border-b">
          <button
            type="button"
            aria-pressed={s.id === value}
            onClick={() => onChoose(s.id)}
            className="group grid w-full grid-cols-[1fr_auto] items-baseline gap-x-5 py-4 text-left hover:bg-tint sm:grid-cols-[1fr_5rem_7rem]"
          >
            <span className="type-name group-hover:text-pen group-aria-pressed:text-pen">
              {s.name}
              {s.description && <span className="block text-base font-normal text-soft">{s.description}</span>}
            </span>
            <span className="type-figure text-[1.0625rem] text-soft max-sm:order-3">{duration(s.duration)}</span>
            <span className="type-figure text-right text-lg">{s.price ? rupiah(s.price) : t('common.free')}</span>
          </button>
        </li>
      ))}
    </ul>
  );
}
