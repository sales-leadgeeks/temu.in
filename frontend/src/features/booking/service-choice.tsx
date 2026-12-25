import { useTranslation } from 'react-i18next';
import type { Schemas } from '@/api/client';
import { Dot } from '@/components/ui/mark';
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
            className="grid w-full grid-cols-[1.25rem_1fr_auto] items-baseline gap-x-4 py-4 text-left hover:bg-tint sm:grid-cols-[1.25rem_1fr_5rem_7rem]"
          >
            <Dot on={s.id === value} className="size-5 self-start text-pen" />
            <span className="type-name text-pen">
              {s.name}
              {s.description && <span className="block text-base font-normal text-soft">{s.description}</span>}
            </span>
            <span className="type-figure text-[1.0625rem] text-soft max-sm:order-3 max-sm:col-start-2">{duration(s.duration)}</span>
            <span className="type-figure text-right text-lg">{s.price ? rupiah(s.price) : t('common.free')}</span>
          </button>
        </li>
      ))}
    </ul>
  );
}
