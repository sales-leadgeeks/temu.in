import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { toast } from 'sonner';
import { z } from 'zod';
import { api, type Schemas } from '@/api/client';
import { bookingNumber } from '@/components/nota';
import { Totals } from '@/components/stat';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import { Alert, EmptyState, ErrorAlert, LoadError, Loading } from '@/components/ui/feedback';
import { Field, Input, PasswordInput } from '@/components/ui/form';
import { DataTable, PageHeader, Pagination, Section } from '@/components/ui/layout';
import { Status, type Tone } from '@/components/ui/mark';
import { cn } from '@/lib/cn';
import { requiredText, useFieldError, useZodForm } from '@/lib/forms';
import { formatInstant, percent, rupiah } from '@/lib/format';
import { usePageMeta } from '@/lib/page';
import { refreshPaths } from '@/lib/query';
import { useProvider } from './shared';

const accountSchema = z.object({
  bank_name: requiredText(100),
  account_holder: requiredText(),
  account_number: z
    .string()
    .trim()
    .regex(/^[\d .-]{6,40}$/, 'accountNumber'),
  password: z.string().min(1, 'required')
});

function AccountDialog({ account, onClose }: { account?: Schemas['PayoutAccount']; onClose: () => void }) {
  const { t } = useTranslation();
  const provider = useProvider();
  const fieldError = useFieldError();
  const form = useZodForm(accountSchema, { bank_name: account?.bank_name ?? '', account_holder: account?.account_holder ?? '', account_number: '', password: '' });
  const save = api.useMutation('put', '/api/providers/{providerId}/payout-account', {
    onSuccess: () => {
      toast.success(t('common.saved'));
      void refreshPaths('/api/providers/{providerId}/balance');
      onClose();
    }
  });
  const { errors } = form.formState;
  return (
    <Dialog open onClose={onClose} title={t('balance.account')} description={t('balance.accountHint')}>
      <form noValidate className="grid gap-5" onSubmit={form.handleSubmit((body) => save.mutate({ params: { path: { providerId: provider.id } }, body }))}>
        <Field label={t('balance.bank')} error={fieldError(errors.bank_name)}>
          {(p) => <Input {...p} autoComplete="off" placeholder="BCA" {...form.register('bank_name')} />}
        </Field>
        <Field label={t('balance.holder')} hint={t('balance.holderHint')} error={fieldError(errors.account_holder)}>
          {(p) => <Input {...p} autoComplete="off" {...form.register('account_holder')} />}
        </Field>
        <Field label={t('balance.number')} error={fieldError(errors.account_number)}>
          {(p) => <Input {...p} inputMode="numeric" autoComplete="off" {...form.register('account_number')} />}
        </Field>
        <Field label={t('account.currentPassword')} error={fieldError(errors.password)}>
          {(p) => <PasswordInput {...p} autoComplete="current-password" {...form.register('password')} />}
        </Field>
        <ErrorAlert error={save.error} />
        <Button type="submit" busy={save.isPending}>
          {t('common.save')}
        </Button>
      </form>
    </Dialog>
  );
}

const payoutTones: Record<Schemas['Payout']['status'], Tone> = { pending: 'wait', paid: 'good', cancelled: 'neutral', returned: 'bad' };

function Payouts() {
  const { t } = useTranslation();
  const provider = useProvider();
  const [page, setPage] = useState(1);
  const { data, error, refetch } = api.useQuery('get', '/api/providers/{providerId}/payouts', { params: { path: { providerId: provider.id }, query: { page, limit: 10 } } });
  if (error) return <LoadError error={error} retry={() => void refetch()} />;
  if (!data || data.payouts.length === 0) return null;
  return (
    <Section title={t('balance.payouts')} className="gap-0 [&_table]:border-t-0">
      <DataTable
        caption={t('balance.payouts')}
        rows={data.payouts}
        rowKey={(p) => p.id}
        columns={[
          { header: t('balance.date'), cell: (p) => formatInstant(p.closed_at ?? p.created_at) },
          { header: t('balance.account'), cell: (p) => `${p.bank_name} •••• ${p.last4}` },
          {
            header: t('common.status'),
            cell: (p) => (
              <>
                <Status tone={payoutTones[p.status]}>{t(`balance.payoutStatus.${p.status}`)}</Status>
                {p.note && <span className="block text-[0.9375rem]">{p.note}</span>}
              </>
            )
          },
          { header: t('admin.amount'), numeric: true, cell: (p) => rupiah(p.amount) }
        ]}
      />
      <Pagination meta={data.pagination} onPage={setPage} />
    </Section>
  );
}

function Entries() {
  const { t } = useTranslation();
  const provider = useProvider();
  const [page, setPage] = useState(1);
  const { data, error, isPending, refetch } = api.useQuery('get', '/api/providers/{providerId}/ledger', { params: { path: { providerId: provider.id }, query: { page, limit: 20 } } });
  return (
    <Section title={t('balance.entries')} className="gap-0 [&_table]:border-t-0">
      {isPending && <Loading className="h-16" />}
      {error && <LoadError error={error} retry={() => void refetch()} />}
      {data?.entries.length === 0 && <EmptyState title={t('balance.noEntries')}>{t('balance.noEntriesHint')}</EmptyState>}
      {data && data.entries.length > 0 && (
        <DataTable
          caption={t('balance.entries')}
          rows={data.entries}
          rowKey={(e) => e.id}
          columns={[
            { header: t('balance.date'), cell: (e) => formatInstant(e.created_at) },
            {
              header: t('balance.what'),
              cell: (e) => (
                <>
                  <span className="font-[600]">{t(`balance.kinds.${e.kind}`)}</span>
                  {e.booking && (
                    <Link to={`/dashboard/bookings/${e.booking.id}`} viewTransition className="link block w-fit font-normal">
                      {[t('nota.numbered', { number: bookingNumber(e.booking.id) }), e.booking.service_name, e.booking.customer_name].filter(Boolean).join(', ')}
                    </Link>
                  )}
                </>
              )
            },
            { header: t('admin.amount'), numeric: true, cell: (e) => <span className={cn(e.amount < 0 && 'text-soft')}>{`${e.amount > 0 ? '+' : ''}${rupiah(e.amount)}`}</span> }
          ]}
        />
      )}
      {data && <Pagination meta={data.pagination} onPage={setPage} />}
    </Section>
  );
}

/** What Temu.in owes the business, where it goes, and how it came about. */
export function BalancePage() {
  const { t } = useTranslation();
  usePageMeta({ title: t('balance.title') });
  const provider = useProvider();
  const [editing, setEditing] = useState(false);
  const { data, error, isPending, refetch } = api.useQuery('get', '/api/providers/{providerId}/balance', { params: { path: { providerId: provider.id } } });
  return (
    <>
      <PageHeader title={t('balance.title')}>{t('balance.hint')}</PageHeader>
      {isPending && <Loading />}
      {error && <LoadError error={error} retry={() => void refetch()} />}
      {data && (
        <div className="arrives grid gap-14">
          <Totals
            items={[
              { label: t('balance.available'), value: rupiah(data.available), hint: data.available < 0 ? t('balance.debtHint') : t('balance.availableHint') },
              { label: t('balance.pending'), value: rupiah(data.pending), hint: t('balance.pendingHint') },
              { label: t('balance.fee'), value: percent(data.fee_percent), hint: t('balance.feeHint') }
            ]}
          />
          <Section title={t('balance.account')}>
            {data.account ? (
              <p>
                <strong className="type-name">{`${data.account.bank_name} •••• ${data.account.last4}`}</strong>
                <span className="block text-soft">{data.account.account_holder}</span>
              </p>
            ) : (
              <Alert tone="warning">{t('balance.noAccount')}</Alert>
            )}
            <Button variant="secondary" className="justify-self-start" onClick={() => setEditing(true)}>
              {data.account ? t('balance.changeAccount') : t('balance.addAccount')}
            </Button>
          </Section>
          <Payouts />
          <Entries />
          {editing && <AccountDialog account={data.account} onClose={() => setEditing(false)} />}
        </div>
      )}
    </>
  );
}
