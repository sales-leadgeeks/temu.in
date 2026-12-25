import { useMutation, useQuery } from '@tanstack/react-query';
import { Plus } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { z } from 'zod';
import { http, type Schemas } from '@/api/client';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import { EmptyState, ErrorAlert, LoadError, Loading } from '@/components/ui/feedback';
import { Field, Input, Select, SwitchRow } from '@/components/ui/form';
import { Badge, DataTable, PageHeader, Pagination } from '@/components/ui/layout';
import { useFieldError, useZodForm } from '@/lib/forms';
import { count, formatDate, rupiah } from '@/lib/format';
import { usePageMeta } from '@/lib/page';
import { queryClient } from '@/lib/query';
import { useProvider } from './shared';

type Promo = Schemas['PromoCode'];

/** The codes of one business, or without an ID those of Temu.in. */
function promoApi(providerId?: string) {
  const path = { providerId: providerId ?? '' };
  return {
    list: async (page: number) => {
      const query = { page, limit: 20 };
      const { data } = providerId ? await http.GET('/api/providers/{providerId}/promo-codes', { params: { path, query } }) : await http.GET('/api/admin/promo-codes', { params: { query } });
      return data!;
    },
    create: (body: Schemas['PromoCodeInput']) => (providerId ? http.POST('/api/providers/{providerId}/promo-codes', { params: { path }, body }) : http.POST('/api/admin/promo-codes', { body })),
    update: (promoId: number, body: Schemas['PromoCodeLimits']) =>
      providerId ? http.PUT('/api/providers/{providerId}/promo-codes/{promoId}', { params: { path: { ...path, promoId } }, body }) : http.PUT('/api/admin/promo-codes/{promoId}', { params: { path: { promoId } }, body })
  };
}

const whole = z.string().regex(/^\d{0,8}$/, 'price');
const schema = z.object({
  code: z
    .string()
    .trim()
    .regex(/^[A-Za-z0-9 ]{3,30}$/, 'promoCode'),
  kind: z.enum(['percent', 'fixed']),
  value: whole.refine((v) => Number(v) > 0, 'required'),
  max_discount: whole,
  min_price: whole,
  starts_on: z.string(),
  ends_on: z.string(),
  max_uses: whole,
  max_uses_per_customer: whole
});

const number = (raw: string) => (raw === '' ? undefined : Number(raw));

function PromoDialog({ promo, providerId, onClose }: { promo: Promo | null; providerId?: string; onClose: () => void }) {
  const { t } = useTranslation();
  const fieldError = useFieldError();
  const text = (n?: number) => (n === undefined ? '' : String(n));
  const form = useZodForm(schema, {
    code: promo?.code ?? '',
    kind: promo?.kind ?? 'percent',
    value: text(promo?.value),
    max_discount: text(promo?.max_discount),
    min_price: promo?.min_price ? text(promo.min_price) : '',
    starts_on: promo?.starts_on ?? '',
    ends_on: promo?.ends_on ?? '',
    max_uses: text(promo?.max_uses),
    max_uses_per_customer: promo ? text(promo.max_uses_per_customer) : '1'
  });
  const [active, setActive] = useState(promo?.is_active ?? true);
  const ours = !providerId;
  const save = useMutation({
    mutationFn: async (v: z.output<typeof schema>) => {
      const limits = { starts_on: v.starts_on || undefined, ends_on: v.ends_on || undefined, max_uses: number(v.max_uses), max_uses_per_customer: number(v.max_uses_per_customer), is_active: active };
      const calls = promoApi(providerId);
      if (promo) await calls.update(promo.id, limits);
      else await calls.create({ ...limits, code: v.code, kind: v.kind, value: Number(v.value), max_discount: v.kind === 'percent' ? number(v.max_discount) : undefined, min_price: number(v.min_price) });
    },
    onSuccess: () => {
      toast.success(t('common.saved'));
      void queryClient.invalidateQueries({ queryKey: ['promo-codes'] });
      onClose();
    }
  });
  const { errors } = form.formState;
  const kind = form.watch('kind');
  const input = (name: 'value' | 'max_discount' | 'min_price' | 'max_uses' | 'max_uses_per_customer', label: string, props: { hint?: string; optional?: boolean; disabled?: boolean } = {}) => (
    <Field label={label} hint={props.hint} optional={props.optional} error={fieldError(errors[name])}>
      {(p) => <Input {...p} inputMode="numeric" disabled={props.disabled} {...form.register(name)} />}
    </Field>
  );
  return (
    <Dialog open onClose={onClose} title={promo ? t('promo.edit', { code: promo.code }) : t('promo.new')} description={promo ? t('promo.editHint') : undefined}>
      <form noValidate className="grid gap-4" onSubmit={form.handleSubmit((v) => save.mutate(v))}>
        {!promo && (
          <>
            <Field label={t('promo.code')} hint={t('promo.codeHint')} error={fieldError(errors.code)}>
              {(p) => <Input {...p} autoCapitalize="characters" autoComplete="off" {...form.register('code')} />}
            </Field>
            <div className="grid grid-cols-2 gap-4">
              <Field label={t('promo.kind')}>
                {(p) => (
                  <Select {...p} {...form.register('kind')}>
                    <option value="percent">{t('promo.percent')}</option>
                    <option value="fixed">{t('promo.fixed')}</option>
                  </Select>
                )}
              </Field>
              {input('value', kind === 'percent' ? t('promo.valuePercent') : t('promo.valueFixed'))}
            </div>
            <div className="grid grid-cols-2 gap-4">
              {kind === 'percent' && input('max_discount', t('promo.maxDiscount'), { optional: !ours })}
              {input('min_price', t('promo.minPrice'), { optional: true })}
            </div>
          </>
        )}
        <div className="grid grid-cols-2 gap-4">
          <Field label={t('promo.startsOn')} optional>
            {(p) => <Input {...p} type="date" {...form.register('starts_on')} />}
          </Field>
          <Field label={t('promo.endsOn')} optional>
            {(p) => <Input {...p} type="date" {...form.register('ends_on')} />}
          </Field>
        </div>
        <div className="grid grid-cols-2 gap-4">
          {input('max_uses', t('promo.maxUses'), { optional: !ours, hint: ours ? undefined : t('promo.noLimit') })}
          {input('max_uses_per_customer', t('promo.maxPerCustomer'), { optional: true, hint: t('promo.noLimit') })}
        </div>
        <SwitchRow label={t('promo.active')} checked={active} onChange={setActive} />
        <ErrorAlert error={save.error} />
        <Button type="submit" busy={save.isPending}>
          {t('common.save')}
        </Button>
      </form>
    </Dialog>
  );
}

function PromoCodes({ providerId, hint }: { providerId?: string; hint: string }) {
  const { t } = useTranslation();
  usePageMeta({ title: t('promo.title') });
  const [page, setPage] = useState(1);
  const [editing, setEditing] = useState<Promo | 'new' | null>(null);
  const { data, error, isPending, refetch } = useQuery({ queryKey: ['promo-codes', providerId, page], queryFn: () => promoApi(providerId).list(page) });
  const add = (
    <Button onClick={() => setEditing('new')}>
      <Plus aria-hidden />
      {t('promo.new')}
    </Button>
  );
  const worth = (p: Promo) => (p.kind === 'percent' ? `${p.value}%${p.max_discount ? `, ${t('promo.upTo', { amount: rupiah(p.max_discount) })}` : ''}` : rupiah(p.value));
  return (
    <>
      <PageHeader title={t('promo.title')} action={add}>
        {hint}
      </PageHeader>
      {isPending && <Loading className="h-20" />}
      {error && <LoadError error={error} retry={() => void refetch()} />}
      {data?.promo_codes.length === 0 && <EmptyState title={t('promo.none')} />}
      {data && data.promo_codes.length > 0 && (
        <DataTable
          caption={t('promo.title')}
          rows={data.promo_codes}
          rowKey={(p) => p.id}
          columns={[
            { header: t('promo.code'), cell: (p) => <strong>{p.code}</strong> },
            { header: t('promo.discount'), cell: worth },
            { header: t('promo.valid'), cell: (p) => (p.starts_on || p.ends_on ? `${p.starts_on ? formatDate(p.starts_on, 'short') : '…'} – ${p.ends_on ? formatDate(p.ends_on, 'short') : '…'}` : t('promo.always')) },
            { header: t('promo.uses'), numeric: true, cell: (p) => (p.max_uses ? `${count(p.uses)} / ${count(p.max_uses)}` : count(p.uses)) },
            { header: t('promo.given'), numeric: true, cell: (p) => rupiah(p.discounted) },
            { header: t('common.status'), cell: (p) => <Badge tone={p.is_active ? 'good' : 'neutral'}>{p.is_active ? t('promo.on') : t('promo.off')}</Badge> },
            {
              header: t('common.actions'),
              cell: (p) => (
                <Button size="sm" variant="secondary" onClick={() => setEditing(p)}>
                  {t('common.edit')}
                  <span className="sr-only">{p.code}</span>
                </Button>
              )
            }
          ]}
        />
      )}
      {data && <Pagination meta={data.pagination} onPage={setPage} />}
      {editing && <PromoDialog promo={editing === 'new' ? null : editing} providerId={providerId} onClose={() => setEditing(null)} />}
    </>
  );
}

export function ProviderPromoPage() {
  const { t } = useTranslation();
  return <PromoCodes providerId={useProvider().id} hint={t('promo.ownerHint')} />;
}

export function AdminPromoPage() {
  const { t } = useTranslation();
  return <PromoCodes hint={t('promo.adminHint')} />;
}
