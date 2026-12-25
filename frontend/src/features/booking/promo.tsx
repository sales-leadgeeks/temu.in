import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { api } from '@/api/client';
import { Button } from '@/components/ui/button';
import { ErrorAlert } from '@/components/ui/feedback';
import { Field, Input } from '@/components/ui/form';
import { Mark } from '@/components/ui/mark';
import { rupiah } from '@/lib/format';

export interface Applied {
  code: string;
  discount: number;
  price: number;
}

/** A discount code for the booking that is about to be confirmed. */
export function PromoInput({ providerId, serviceId, applied, onApply }: { providerId: string; serviceId: string; applied: Applied | null; onApply: (applied: Applied | null) => void }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [code, setCode] = useState('');
  const check = api.useMutation('post', '/api/promo-codes/check', { onSuccess: onApply });
  if (applied) {
    return (
      <div role="status" className="flex flex-wrap items-center justify-between gap-3 border-y py-3">
        <p className="flex items-start gap-2">
          <Mark kind="tick" className="mt-[0.2rem] text-pen" />
          <span>
            <strong>{applied.code}</strong>: {t('promo.saves', { amount: rupiah(applied.discount) })}
          </span>
        </p>
        <Button
          variant="quiet"
          size="sm"
          onClick={() => {
            onApply(null);
            setCode('');
          }}
        >
          {t('promo.remove')}
        </Button>
      </div>
    );
  }
  if (!open) {
    return (
      <Button variant="quiet" className="justify-self-start" onClick={() => setOpen(true)}>
        {t('promo.have')}
      </Button>
    );
  }
  return (
    <form
      className="grid gap-3"
      onSubmit={(e) => {
        e.preventDefault();
        if (code.trim()) check.mutate({ body: { provider_id: providerId, service_id: serviceId, code } });
      }}
    >
      <div className="flex items-end gap-3">
        <Field label={t('promo.code')} className="flex-1">
          {(p) => <Input {...p} autoCapitalize="characters" autoComplete="off" maxLength={40} value={code} onChange={(e) => setCode(e.target.value)} />}
        </Field>
        <Button type="submit" variant="secondary" className="min-h-12" busy={check.isPending}>
          {t('promo.apply')}
        </Button>
      </div>
      <ErrorAlert error={check.error} />
    </form>
  );
}
