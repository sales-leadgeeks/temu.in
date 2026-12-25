import { useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useParams, useSearchParams } from 'react-router';
import { toast } from 'sonner';
import { z } from 'zod';
import { api, type Schemas } from '@/api/client';
import { ApiError } from '@/api/errors';
import { NotFoundPage } from '@/app/status-pages';
import { BookingNumber, bookingNumber } from '@/components/nota';
import { Stars } from '@/components/rating';
import { Button } from '@/components/ui/button';
import { ConfirmDialog, Dialog } from '@/components/ui/dialog';
import { Alert, EmptyState, ErrorAlert, Loading, LoadError, PageLoading } from '@/components/ui/feedback';
import { Checkbox, Field, Input, Select, Textarea } from '@/components/ui/form';
import { DataTable, Facts, PageHeader, Pagination, Section } from '@/components/ui/layout';
import { Status, type Tone } from '@/components/ui/mark';
import { BookingBadge, PaymentBadge } from '@/features/booking/status';
import { categoryName } from '@/features/discovery/category';
import { useDuration } from '@/lib/duration';
import { requiredText, useFieldError, useZodForm } from '@/lib/forms';
import { count, formatDate, formatInstant, rupiah } from '@/lib/format';
import { useListParams } from '@/lib/list-params';
import { usePageMeta } from '@/lib/page';
import { refreshPaths } from '@/lib/query';
import { useSession } from '@/lib/session';

const refresh = () => void refreshPaths('/api/admin');

interface ListProps<T> {
  title: string;
  hint?: string;
  action?: ReactNode;
  filters?: ReactNode;
  query: { data?: { pagination: Schemas['Pagination'] }; error: unknown; isPending: boolean; refetch: () => unknown };
  rows?: T[];
  children: (rows: T[]) => ReactNode;
  onPage: (page: number) => void;
  /** 2 for a list below another one on the same page. */
  level?: 1 | 2;
}

/** Title, filters, the three states of a list, and paging. */
function ListPage<T>({ title, hint, action, filters, query, rows, children, onPage, level = 1 }: ListProps<T>) {
  const { t } = useTranslation();
  usePageMeta({ title });
  const [params] = useSearchParams();
  const searched = [...params.keys()].some((key) => key !== 'page');
  return (
    <>
      {level === 1 ? (
        <PageHeader title={title} action={action}>
          {hint}
        </PageHeader>
      ) : (
        <h2 className="type-heading mb-5">{title}</h2>
      )}
      {filters && <div className="mb-8 grid gap-x-5 gap-y-4 sm:grid-cols-2 lg:grid-cols-5">{filters}</div>}
      {query.isPending && <Loading rows={6} className="h-16" />}
      {Boolean(query.error) && <LoadError error={query.error} retry={() => void query.refetch()} />}
      {rows?.length === 0 && <EmptyState title={searched ? t('common.nothingFound') : t('common.nothingYet')} />}
      {rows && rows.length > 0 && children(rows)}
      {query.data && <Pagination meta={query.data.pagination} onPage={onPage} />}
    </>
  );
}

function SearchField({ value, onChange, placeholder }: { value?: string; onChange: (value: string) => void; placeholder?: string }) {
  const { t } = useTranslation();
  return (
    <Field label={t('common.search')} className="sm:col-span-2">
      {(p) => (
        <Input
          {...p}
          key={value}
          type="search"
          maxLength={100}
          placeholder={placeholder}
          defaultValue={value}
          onBlur={(e) => e.target.value !== (value ?? '') && onChange(e.target.value)}
          onKeyDown={(e) => e.key === 'Enter' && e.currentTarget.blur()}
        />
      )}
    </Field>
  );
}

function Choice<T extends string>({ label, value, options, onChange }: { label: string; value?: string; options: readonly (readonly [T, string])[]; onChange: (value: string) => void }) {
  const { t } = useTranslation();
  return (
    <Field label={label}>
      {(p) => (
        <Select {...p} value={value ?? ''} onChange={(e) => onChange(e.target.value)}>
          <option value="">{t('common.all')}</option>
          {options.map(([v, name]) => (
            <option key={v} value={v}>
              {name}
            </option>
          ))}
        </Select>
      )}
    </Field>
  );
}

function DateField({ label, value, onChange }: { label: string; value?: string; onChange: (value: string) => void }) {
  return <Field label={label}>{(p) => <Input {...p} type="date" value={value ?? ''} onChange={(e) => onChange(e.target.value)} />}</Field>;
}

/** Asks for a reason before something with consequences. */
function ReasonDialog({ title, description, confirm, label, optional, busy, error, onClose, onConfirm }: { title: string; description?: string; confirm: string; label: string; optional?: boolean; busy: boolean; error: unknown; onClose: () => void; onConfirm: (reason: string) => void }) {
  const [reason, setReason] = useState('');
  return (
    <ConfirmDialog open onClose={onClose} title={title} description={description} confirm={confirm} busy={busy} disabled={!optional && !reason.trim()} onConfirm={() => onConfirm(reason.trim())}>
      <Field label={label} optional={optional}>
        {(p) => <Textarea {...p} maxLength={500} value={reason} onChange={(e) => setReason(e.target.value)} />}
      </Field>
      <ErrorAlert error={error} />
    </ConfirmDialog>
  );
}

const providerTones: Record<Schemas['ProviderStatus'], Tone> = { pending: 'wait', approved: 'good', rejected: 'neutral', suspended: 'bad' };

export function ProviderStatusBadge({ status }: { status: Schemas['ProviderStatus'] }) {
  const { t } = useTranslation();
  return (
    <Status plain tone={providerTones[status]}>
      {t(`admin.providerStatus.${status}`)}
    </Status>
  );
}

export function AdminProvidersPage() {
  const { t } = useTranslation();
  const { values, page, set } = useListParams('q', 'status');
  const statuses: Schemas['ProviderStatus'][] = ['pending', 'approved', 'rejected', 'suspended'];
  const status = statuses.find((s) => s === values.status);
  const query = api.useQuery('get', '/api/admin/providers', { params: { query: { q: values.q, status, page, limit: 20 } } });
  return (
    <ListPage
      title={t('admin.nav.providers')}
      query={query}
      rows={query.data?.providers}
      onPage={(p) => set({ page: String(p) })}
      filters={
        <>
          <SearchField value={values.q} onChange={(q) => set({ q })} placeholder={t('admin.searchProviders')} />
          <Choice label={t('common.status')} value={status} options={statuses.map((s) => [s, t(`admin.providerStatus.${s}`)] as const)} onChange={(v) => set({ status: v })} />
        </>
      }
    >
      {(rows) => (
        <DataTable
          caption={t('admin.nav.providers')}
          rows={rows}
          rowKey={(p) => p.id}
          columns={[
            {
              header: t('provider.businessName'),
              cell: (p) => (
                <>
                  <Link to={`/admin/providers/${p.id}`} className="link">
                    {p.business_name}
                  </Link>
                  <span className="block type-small text-soft">
                    {categoryName(p.category)}, {p.city || '–'}
                  </span>
                </>
              )
            },
            {
              header: t('admin.owner'),
              cell: (p) => (
                <>
                  {p.owner_name}
                  <span className="block type-small break-all text-soft">{p.owner_email}</span>
                </>
              )
            },
            { header: t('common.status'), cell: (p) => <ProviderStatusBadge status={p.status} /> },
            { header: t('admin.appliedAt'), cell: (p) => formatInstant(p.created_at) }
          ]}
        />
      )}
    </ListPage>
  );
}

type Decision = 'approve' | 'reject' | 'suspend' | 'restore';

export function AdminProviderPage() {
  const { t } = useTranslation();
  const duration = useDuration();
  const { id = '' } = useParams();
  const path = { providerId: id };
  const [asking, setAsking] = useState<'reject' | 'suspend' | null>(null);
  const { data, error, isPending, refetch } = api.useQuery('get', '/api/admin/providers/{providerId}', { params: { path } });
  usePageMeta({ title: data?.provider.business_name ?? t('admin.nav.providers') });
  const decide = api.useMutation('post', '/api/admin/providers/{providerId}/decision', {
    onSuccess: () => {
      setAsking(null);
      toast.success(t('admin.decided'));
      refresh();
    }
  });
  if (isPending) return <PageLoading />;
  if ((error as unknown) instanceof ApiError && (error as unknown as ApiError).status === 404) return <NotFoundPage />;
  if (error) return <LoadError error={error} retry={() => void refetch()} />;
  const { provider, owner } = data;
  const send = (decision: Decision, reason = '') => decide.mutate({ params: { path }, body: { decision, reason } });
  return (
    <>
      <PageHeader title={provider.business_name} back={{ to: '/admin/providers', label: t('admin.nav.providers') }}>
        <ProviderStatusBadge status={provider.status} />
      </PageHeader>
      <div className="grid max-w-3xl gap-12">
        {provider.status_reason && <Alert title={t('admin.reason')}>{provider.status_reason}</Alert>}
        <div className="border-t-2 border-print">
          <Facts
            items={[
              [t('discovery.category'), categoryName(provider.category)],
              [t('provider.description'), provider.description],
              [t('provider.address'), [provider.address, provider.city].filter(Boolean).join(', ')],
              [t('provider.phone'), provider.phone],
              [t('provider.timezone'), provider.timezone_label],
              [t('discovery.cancellation'), duration(provider.rules.cancellation_cutoff_hours * 60)],
              [t('admin.appliedAt'), formatInstant(provider.created_at)],
              [t('admin.reviewedAt'), provider.reviewed_at && formatInstant(provider.reviewed_at)]
            ]}
          />
          {provider.photos.length > 0 && (
            <ul className="mt-5 grid grid-cols-3 gap-2 sm:grid-cols-4">
              {provider.photos.map((p, i) => (
                <li key={p.id}>
                  <a href={p.large_url} target="_blank" rel="noreferrer">
                    <img src={p.small_url} alt={t('discovery.photo', { n: i + 1, total: provider.photos.length })} className="aspect-[4/3] w-full object-cover" />
                  </a>
                </li>
              ))}
            </ul>
          )}
        </div>
        <Section title={t('admin.owner')} className="gap-0">
          <Facts
            items={[
              [t('auth.name'), owner.name],
              [t('auth.email'), owner.email],
              [t('booking.phone'), owner.phone],
              [t('admin.memberSince'), formatInstant(owner.created_at)]
            ]}
          />
        </Section>
        {!asking && <ErrorAlert error={decide.error} />}
        <div className="flex flex-wrap items-center gap-x-6 gap-y-3">
          {provider.status === 'pending' && (
            <>
              <Button busy={decide.isPending} onClick={() => send('approve')}>
                {t('admin.approve')}
              </Button>
              <Button variant="dangerQuiet" onClick={() => setAsking('reject')}>
                {t('admin.reject')}
              </Button>
            </>
          )}
          {provider.status === 'approved' && (
            <>
              <Button asChild variant="secondary">
                <Link to={`/p/${provider.slug}`}>{t('provider.publicPage')}</Link>
              </Button>
              <Button variant="dangerQuiet" onClick={() => setAsking('suspend')}>
                {t('admin.suspend')}
              </Button>
            </>
          )}
          {provider.status === 'suspended' && (
            <Button busy={decide.isPending} onClick={() => send('restore')}>
              {t('admin.restore')}
            </Button>
          )}
          <Button asChild variant="quiet">
            <Link to={`/admin/bookings?provider_id=${provider.id}`}>{t('admin.showBookings')}</Link>
          </Button>
        </div>
      </div>
      {asking && (
        <ReasonDialog
          title={asking === 'reject' ? t('admin.rejectTitle') : t('admin.suspendProviderTitle')}
          description={asking === 'reject' ? t('admin.rejectBody') : t('admin.suspendProviderBody')}
          confirm={asking === 'reject' ? t('admin.reject') : t('admin.suspend')}
          label={t('admin.reasonForOwner')}
          busy={decide.isPending}
          error={decide.error}
          onClose={() => setAsking(null)}
          onConfirm={(reason) => send(asking, reason)}
        />
      )}
    </>
  );
}

export function AdminUsersPage() {
  const { t } = useTranslation();
  const me = useSession((s) => s.account);
  const { values, page, set } = useListParams('q', 'role', 'status');
  const role = (['user', 'admin'] as const).find((r) => r === values.role);
  const status = (['active', 'suspended'] as const).find((s) => s === values.status);
  const query = api.useQuery('get', '/api/admin/users', { params: { query: { q: values.q, role, status, page, limit: 20 } } });
  const [target, setTarget] = useState<{ user: Schemas['AdminUser']; action: 'suspend' | 'role' | 'twoFactor' } | null>(null);
  const done = {
    onSuccess: () => {
      setTarget(null);
      toast.success(t('common.saved'));
      refresh();
    }
  };
  const suspend = api.useMutation('post', '/api/admin/users/{userId}/suspend', done);
  const restore = api.useMutation('post', '/api/admin/users/{userId}/restore', done);
  const setRole = api.useMutation('put', '/api/admin/users/{userId}/role', done);
  const resetTwoFactor = api.useMutation('post', '/api/admin/users/{userId}/reset-two-factor', done);
  const next = target?.user.role === 'admin' ? 'user' : 'admin';
  return (
    <>
      <ListPage
        title={t('admin.nav.users')}
        query={query}
        rows={query.data?.users}
        onPage={(p) => set({ page: String(p) })}
        filters={
          <>
            <SearchField value={values.q} onChange={(q) => set({ q })} placeholder={t('admin.searchUsers')} />
            <Choice label={t('admin.role')} value={role} options={[['user', t('admin.roles.user')] as const, ['admin', t('admin.roles.admin')] as const]} onChange={(v) => set({ role: v })} />
            <Choice label={t('common.status')} value={status} options={[['active', t('admin.active')] as const, ['suspended', t('admin.suspended')] as const]} onChange={(v) => set({ status: v })} />
          </>
        }
      >
        {(rows) => (
          <>
            <ErrorAlert error={restore.error} className="mb-4" />
            <DataTable
              caption={t('admin.nav.users')}
              rows={rows}
              rowKey={(u) => u.id}
              columns={[
                {
                  header: t('auth.name'),
                  cell: (u) => (
                    <>
                      <span className="font-bold">{u.name || '–'}</span>
                      <span className="block type-small break-all text-soft">{u.email}</span>
                    </>
                  )
                },
                {
                  header: t('common.status'),
                  cell: (u) => (
                    <span className="flex flex-wrap items-center gap-x-5 gap-y-1">
                      {u.role === 'admin' && <Status plain tone="good" className="font-bold">{t('admin.roles.admin')}</Status>}
                      {u.suspended_at ? <Status plain tone="bad">{t('admin.suspended')}</Status> : <Status plain tone={u.is_verified ? 'good' : 'open'}>{u.is_verified ? t('admin.active') : t('admin.unverified')}</Status>}
                      {u.suspension_reason && <span className="basis-full type-small">{u.suspension_reason}</span>}
                    </span>
                  )
                },
                { header: t('admin.memberSince'), cell: (u) => formatInstant(u.created_at) },
                {
                  header: t('common.actions'),
                  cell: (u) =>
                    u.id === me?.id ? (
                      <span className="type-small text-soft">{t('admin.you')}</span>
                    ) : (
                      <span className="flex flex-wrap items-center gap-x-5 gap-y-1">
                        {u.suspended_at ? (
                          <Button size="sm" variant="secondary" busy={restore.isPending && restore.variables.params.path.userId === u.id} onClick={() => restore.mutate({ params: { path: { userId: u.id } } })}>
                            {t('admin.restore')}
                          </Button>
                        ) : (
                          <Button size="sm" variant="remove" onClick={() => setTarget({ user: u, action: 'suspend' })}>
                            {t('admin.suspend')}
                          </Button>
                        )}
                        <Button size="sm" variant="quiet" onClick={() => setTarget({ user: u, action: 'role' })}>
                          {u.role === 'admin' ? t('admin.removeAdmin') : t('admin.makeAdmin')}
                        </Button>
                        {u.two_factor && (
                          <Button size="sm" variant="quiet" onClick={() => setTarget({ user: u, action: 'twoFactor' })}>
                            {t('admin.resetTwoFactor')}
                          </Button>
                        )}
                      </span>
                    )
                }
              ]}
            />
          </>
        )}
      </ListPage>
      {target?.action === 'suspend' && (
        <ReasonDialog
          title={t('admin.suspendUserTitle', { name: target.user.name || target.user.email })}
          description={t('admin.suspendUserBody')}
          confirm={t('admin.suspend')}
          label={t('admin.reasonForUser')}
          busy={suspend.isPending}
          error={suspend.error}
          onClose={() => setTarget(null)}
          onConfirm={(reason) => suspend.mutate({ params: { path: { userId: target.user.id } }, body: { reason } })}
        />
      )}
      {target?.action === 'twoFactor' && (
        <ConfirmDialog
          open
          onClose={() => setTarget(null)}
          title={t('admin.resetTwoFactorTitle', { name: target.user.name || target.user.email })}
          description={t('admin.resetTwoFactorBody')}
          confirm={t('admin.resetTwoFactor')}
          busy={resetTwoFactor.isPending}
          onConfirm={() => resetTwoFactor.mutate({ params: { path: { userId: target.user.id } } })}
        >
          <ErrorAlert error={resetTwoFactor.error} />
        </ConfirmDialog>
      )}
      {target?.action === 'role' && (
        <ConfirmDialog
          open
          variant={next === 'admin' ? 'danger' : 'primary'}
          onClose={() => setTarget(null)}
          title={next === 'admin' ? t('admin.makeAdminTitle', { name: target.user.name || target.user.email }) : t('admin.removeAdminTitle', { name: target.user.name || target.user.email })}
          description={next === 'admin' ? t('admin.makeAdminBody') : t('admin.removeAdminBody')}
          confirm={next === 'admin' ? t('admin.makeAdmin') : t('admin.removeAdmin')}
          busy={setRole.isPending}
          onConfirm={() => setRole.mutate({ params: { path: { userId: target.user.id } }, body: { role: next } })}
        >
          <ErrorAlert error={setRole.error} />
        </ConfirmDialog>
      )}
    </>
  );
}

const bookingStatuses: Schemas['BookingStatus'][] = ['pending', 'confirmed', 'completed', 'cancelled', 'expired', 'no_show'];

export function AdminBookingsPage() {
  const { t } = useTranslation();
  const { values, page, set } = useListParams('q', 'status', 'from', 'to', 'provider_id');
  const status = bookingStatuses.find((s) => s === values.status);
  const query = api.useQuery('get', '/api/admin/bookings', { params: { query: { ...values, status, page, limit: 20 } } });
  const [cancelling, setCancelling] = useState<Schemas['AdminBooking'] | null>(null);
  const cancel = api.useMutation('post', '/api/bookings/{bookingId}/cancel', {
    onSuccess: () => {
      setCancelling(null);
      toast.success(t('booking.cancelled'));
      refresh();
    }
  });
  return (
    <>
      <ListPage
        title={t('admin.nav.bookings')}
        query={query}
        rows={query.data?.bookings}
        onPage={(p) => set({ page: String(p) })}
        action={
          values.provider_id && (
            <Button variant="secondary" size="sm" onClick={() => set({ provider_id: '' })}>
              {t('admin.allProviders')}
            </Button>
          )
        }
        filters={
          <>
            <SearchField value={values.q} onChange={(q) => set({ q })} placeholder={t('admin.searchBookings')} />
            <Choice label={t('common.status')} value={status} options={bookingStatuses.map((s) => [s, t(`booking.status.${s}`)] as const)} onChange={(v) => set({ status: v })} />
            <DateField label={t('common.from')} value={values.from} onChange={(from) => set({ from })} />
            <DateField label={t('common.to')} value={values.to} onChange={(to) => set({ to })} />
          </>
        }
      >
        {(rows) => (
          <DataTable
            caption={t('admin.nav.bookings')}
            rows={rows}
            rowKey={(b) => b.id}
            columns={[
              { header: t('booking.number'), cell: (b) => <BookingNumber id={b.id} /> },
              {
                header: t('booking.when'),
                cell: (b) => (
                  <>
                    {formatDate(b.booking_date, 'short')}, {b.start_time} {b.timezone_label}
                    <span className="block type-small text-soft">{b.service_name}</span>
                  </>
                )
              },
              {
                header: t('provider.customer'),
                cell: (b) => (
                  <>
                    {b.customer_name || '–'}
                    <span className="block type-small break-all text-soft">{b.customer_email}</span>
                  </>
                )
              },
              {
                header: t('booking.provider'),
                cell: (b) => (
                  <Link to={`/admin/providers/${b.provider_id}`} className="link">
                    {b.provider_name}
                  </Link>
                )
              },
              {
                header: t('common.status'),
                cell: (b) => (
                  <span className="flex flex-wrap items-center gap-x-5 gap-y-1">
                    <BookingBadge plain status={b.status} />
                    {b.price > 0 && <PaymentBadge plain status={b.payment_status} />}
                  </span>
                )
              },
              { header: t('booking.total'), numeric: true, cell: (b) => (b.price ? rupiah(b.price) : t('common.free')) },
              {
                header: t('common.actions'),
                cell: (b) => (
                  <span className="flex flex-wrap items-center gap-x-5 gap-y-1">
                    {(b.status === 'pending' || b.status === 'confirmed') && (
                      <Button size="sm" variant="remove" onClick={() => setCancelling(b)}>
                        {t('common.cancelIt')}
                      </Button>
                    )}
                    {b.order_id && (
                      <Button asChild size="sm" variant="quiet">
                        <Link to={`/admin/payments?q=${encodeURIComponent(b.order_id)}`}>{t('admin.payment')}</Link>
                      </Button>
                    )}
                  </span>
                )
              }
            ]}
          />
        )}
      </ListPage>
      {cancelling && (
        <ReasonDialog
          title={t('admin.cancelBookingTitle', { number: bookingNumber(cancelling.id) })}
          description={cancelling.payment_status === 'paid' ? t('admin.cancelBookingPaid', { amount: rupiah(cancelling.price) }) : t('admin.cancelBookingBody')}
          confirm={t('booking.cancelConfirm')}
          label={t('admin.reasonForBoth')}
          busy={cancel.isPending}
          error={cancel.error}
          onClose={() => setCancelling(null)}
          onConfirm={(reason) => cancel.mutate({ params: { path: { bookingId: cancelling.id } }, body: { reason } })}
        />
      )}
    </>
  );
}

const paymentStatuses: Schemas['PaymentStatus'][] = ['created', 'pending', 'failed', 'expired', 'cancelled', 'succeeded', 'refunded'];
const paymentTones: Partial<Record<Schemas['PaymentStatus'], Tone>> = { succeeded: 'good', pending: 'open', created: 'open', failed: 'bad' };

export function AdminPaymentsPage() {
  const { t } = useTranslation();
  const { values, page, set } = useListParams('q', 'status');
  const status = paymentStatuses.find((s) => s === values.status);
  const query = api.useQuery('get', '/api/admin/payments', { params: { query: { q: values.q, status, page, limit: 20 } } });
  return (
    <ListPage
      title={t('admin.nav.payments')}
      query={query}
      rows={query.data?.payments}
      onPage={(p) => set({ page: String(p) })}
      filters={
        <>
          <SearchField value={values.q} onChange={(q) => set({ q })} placeholder={t('admin.searchPayments')} />
          <Choice label={t('common.status')} value={status} options={paymentStatuses.map((s) => [s, t(`admin.paymentStatus.${s}`)] as const)} onChange={(v) => set({ status: v })} />
        </>
      }
    >
      {(rows) => (
        <DataTable
          caption={t('admin.nav.payments')}
          rows={rows}
          rowKey={(p) => p.id}
          columns={[
            {
              header: t('booking.orderNumber'),
              cell: (p) => (
                <>
                  <span className="break-all">{p.order_id}</span>
                  {p.transaction_id && <span className="block type-small break-all text-soft">{p.transaction_id}</span>}
                </>
              )
            },
            {
              header: t('admin.booking'),
              cell: (p) =>
                p.booking_id ? (
                  <Link to={`/admin/bookings?q=${p.booking_id}`} className="link">
                    <BookingNumber id={p.booking_id} />
                  </Link>
                ) : (
                  '–'
                )
            },
            { header: t('admin.method'), cell: (p) => p.payment_type || '–' },
            { header: t('common.status'), cell: (p) => <Status plain tone={paymentTones[p.status]}>{t(`admin.paymentStatus.${p.status}`)}</Status> },
            {
              header: t('admin.amount'),
              numeric: true,
              cell: (p) => (
                <>
                  {rupiah(p.amount)}
                  {p.received_amount !== 0 && p.received_amount !== p.amount && <span className="block type-small text-num">{t('admin.receivedAmount', { amount: rupiah(p.received_amount) })}</span>}
                </>
              )
            },
            { header: t('booking.paidAt'), cell: (p) => (p.paid_at ? formatInstant(p.paid_at) : '–') }
          ]}
        />
      )}
    </ListPage>
  );
}

const refundStatuses: Schemas['RefundStatus'][] = ['manual_required', 'pending', 'processing', 'succeeded', 'dismissed'];
const refundTones: Record<Schemas['RefundStatus'], Tone> = { manual_required: 'wait', pending: 'open', processing: 'open', succeeded: 'good', dismissed: 'neutral' };

const payoutStatuses: Schemas['AdminPayout']['status'][] = ['pending', 'paid', 'cancelled', 'returned'];
const payoutTones: Record<Schemas['AdminPayout']['status'], Tone> = { pending: 'wait', paid: 'good', cancelled: 'neutral', returned: 'bad' };

function PayoutDialog({ balance, onClose }: { balance: Schemas['ProviderBalance']; onClose: () => void }) {
  const { t } = useTranslation();
  const [amount, setAmount] = useState(String(balance.available));
  const create = api.useMutation('post', '/api/admin/payouts', {
    onSuccess: () => {
      toast.success(t('admin.payoutCreated'));
      refresh();
      onClose();
    }
  });
  return (
    <ConfirmDialog
      open
      variant="primary"
      onClose={onClose}
      title={t('admin.payoutTitle', { name: balance.business_name })}
      description={t('admin.payoutBody')}
      confirm={t('admin.createPayout')}
      busy={create.isPending}
      disabled={!/^[1-9]\d{0,11}$/.test(amount)}
      onConfirm={() => create.mutate({ body: { provider_id: balance.provider_id, amount: Number(amount) } })}
    >
      <Field label={t('admin.payoutAmount')} hint={t('admin.payoutMax', { amount: rupiah(balance.available) })}>
        {(p) => <Input {...p} inputMode="numeric" value={amount} onChange={(e) => setAmount(e.target.value)} />}
      </Field>
      <ErrorAlert error={create.error} />
    </ConfirmDialog>
  );
}

/** Businesses with money to come. */
function Balances() {
  const { t } = useTranslation();
  const [page, setPage] = useState(1);
  const [q, setQ] = useState('');
  const [target, setTarget] = useState<Schemas['ProviderBalance'] | null>(null);
  const { data, error, isPending, refetch } = api.useQuery('get', '/api/admin/balances', { params: { query: { q, page, limit: 20 } } });
  return (
    <section className="mb-16">
      <h2 className="type-heading mb-5">{t('admin.balances')}</h2>
      <div className="mb-8 max-w-sm">
        <SearchField
          value={q}
          onChange={(text) => {
            setQ(text);
            setPage(1);
          }}
          placeholder={t('provider.businessName')}
        />
      </div>
      {isPending && <Loading className="h-16" />}
      {error && <LoadError error={error} retry={() => void refetch()} />}
      {data?.balances.length === 0 && <EmptyState title={t('admin.noBalances')} />}
      {data && data.balances.length > 0 && (
        <DataTable
          caption={t('admin.balances')}
          rows={data.balances}
          rowKey={(b) => b.provider_id}
          columns={[
            { header: t('provider.businessName'), cell: (b) => <strong>{b.business_name}</strong> },
            { header: t('balance.account'), cell: (b) => (b.account_changed_at ? t('admin.accountChanged', { when: formatInstant(b.account_changed_at) }) : <Status plain tone="wait">{t('admin.noAccount')}</Status>) },
            { header: t('balance.pending'), numeric: true, cell: (b) => rupiah(b.pending) },
            { header: t('balance.available'), numeric: true, cell: (b) => rupiah(b.available) },
            {
              header: t('common.actions'),
              cell: (b) =>
                b.available > 0 && b.account_changed_at ? (
                  <Button size="sm" onClick={() => setTarget(b)}>
                    {t('admin.createPayout')}
                    <span className="sr-only">{b.business_name}</span>
                  </Button>
                ) : (
                  '–'
                )
            }
          ]}
        />
      )}
      {data && <Pagination meta={data.pagination} onPage={setPage} />}
      {target && <PayoutDialog balance={target} onClose={() => setTarget(null)} />}
    </section>
  );
}

export function AdminPayoutsPage() {
  const { t } = useTranslation();
  const { values, page, set } = useListParams('status');
  const status = payoutStatuses.find((s) => s === values.status);
  const query = api.useQuery('get', '/api/admin/payouts', { params: { query: { status, page, limit: 20 } } });
  const [target, setTarget] = useState<{ payout: Schemas['AdminPayout']; action: 'paid' | 'cancel' | 'returned' } | null>(null);
  const done = {
    onSuccess: () => {
      setTarget(null);
      toast.success(t('common.saved'));
      refresh();
    }
  };
  const paid = api.useMutation('post', '/api/admin/payouts/{payoutId}/paid', done);
  const cancel = api.useMutation('post', '/api/admin/payouts/{payoutId}/cancel', done);
  const returned = api.useMutation('post', '/api/admin/payouts/{payoutId}/returned', done);
  const amount = rupiah(target?.payout.amount ?? 0);
  const steps = {
    paid: { change: paid, title: t('admin.payoutPaidTitle', { amount }), body: t('admin.payoutPaidBody', { name: target?.payout.business_name ?? '' }), confirm: t('admin.settle'), label: t('admin.reference') },
    cancel: { change: cancel, title: t('admin.payoutCancelTitle', { amount }), body: t('admin.payoutCancelBody'), confirm: t('admin.cancelPayout'), label: t('admin.reason') },
    returned: { change: returned, title: t('admin.payoutReturnedTitle', { amount }), body: t('admin.payoutReturnedBody'), confirm: t('admin.payoutReturned'), label: t('admin.reason') }
  };
  const step = target && steps[target.action];
  return (
    <>
      <PageHeader title={t('admin.nav.payouts')}>{t('admin.payoutsHint')}</PageHeader>
      <Balances />
      <ListPage
        title={t('admin.transfers')}
        level={2}
        query={query}
        rows={query.data?.payouts}
        onPage={(p) => set({ page: String(p) })}
        filters={<Choice label={t('common.status')} value={status} options={payoutStatuses.map((s) => [s, t(`balance.payoutStatus.${s}`)] as const)} onChange={(v) => set({ status: v })} />}
      >
        {(rows) => (
          <DataTable
            caption={t('admin.transfers')}
            rows={rows}
            rowKey={(p) => p.id}
            columns={[
              {
                header: t('provider.businessName'),
                cell: (p) => (
                  <>
                    <strong>{p.business_name}</strong>
                    <span className="block type-small text-soft">{formatInstant(p.created_at)}</span>
                  </>
                )
              },
              {
                header: t('balance.account'),
                cell: (p) => (
                  <>
                    <span className="block font-bold">{`${p.bank_name} ${p.account_number ?? `•••• ${p.last4}`}`}</span>
                    <span className="type-small">{p.account_holder}</span>
                  </>
                )
              },
              {
                header: t('common.status'),
                cell: (p) => (
                  <>
                    <Status plain tone={payoutTones[p.status]}>{t(`balance.payoutStatus.${p.status}`)}</Status>
                    {p.note && <span className="block type-small">{p.note}</span>}
                  </>
                )
              },
              { header: t('admin.amount'), numeric: true, cell: (p) => rupiah(p.amount) },
              {
                header: t('common.actions'),
                cell: (p) =>
                  p.status === 'pending' ? (
                    <span className="flex flex-wrap items-center gap-x-5 gap-y-1">
                      <Button size="sm" onClick={() => setTarget({ payout: p, action: 'paid' })}>
                        {t('admin.settle')}
                      </Button>
                      <Button size="sm" variant="remove" onClick={() => setTarget({ payout: p, action: 'cancel' })}>
                        {t('admin.cancelPayout')}
                      </Button>
                    </span>
                  ) : p.status === 'paid' ? (
                    <Button size="sm" variant="quiet" onClick={() => setTarget({ payout: p, action: 'returned' })}>
                      {t('admin.payoutReturned')}
                    </Button>
                  ) : (
                    '–'
                  )
              }
            ]}
          />
        )}
      </ListPage>
      {target && step && (
        <ReasonDialog
          title={step.title}
          description={step.body}
          confirm={step.confirm}
          label={step.label}
          busy={step.change.isPending}
          error={step.change.error}
          onClose={() => setTarget(null)}
          onConfirm={(note) => step.change.mutate({ params: { path: { payoutId: target.payout.id } }, body: { note: note.slice(0, 120) } })}
        />
      )}
    </>
  );
}

export function AdminRefundsPage() {
  const { t, i18n } = useTranslation();
  const { values, page, set } = useListParams('status');
  const status = refundStatuses.find((s) => s === values.status);
  const query = api.useQuery('get', '/api/admin/refunds', { params: { query: { status, page, limit: 20 } } });
  const [target, setTarget] = useState<{ refund: Schemas['AdminRefund']; action: 'settle' | 'dismiss' } | null>(null);
  const done = {
    onSuccess: () => {
      setTarget(null);
      toast.success(t('common.saved'));
      refresh();
    }
  };
  const settle = api.useMutation('post', '/api/admin/refunds/{refundId}/settle', done);
  const retry = api.useMutation('post', '/api/admin/refunds/{refundId}/retry', done);
  const dismiss = api.useMutation('post', '/api/admin/refunds/{refundId}/dismiss', done);
  const reason = (code: string) => (i18n.exists(`admin.refundReason.${code}`) ? t(`admin.refundReason.${code}` as 'admin.refundReason.external') : code);
  return (
    <>
      <ListPage
        title={t('admin.nav.refunds')}
        hint={t('admin.refundsHint')}
        query={query}
        rows={query.data?.refunds}
        onPage={(p) => set({ page: String(p) })}
        filters={<Choice label={t('common.status')} value={status} options={refundStatuses.map((s) => [s, t(`admin.refundStatus.${s}`)] as const)} onChange={(v) => set({ status: v })} />}
      >
        {(rows) => (
          <>
            <ErrorAlert error={retry.error} className="mb-4" />
            <DataTable
              caption={t('admin.nav.refunds')}
              rows={rows}
              rowKey={(r) => r.id}
              columns={[
                {
                  header: t('provider.customer'),
                  cell: (r) => (
                    <>
                      <span className="font-bold">{r.customer_name || '–'}</span>
                      <span className="block type-small break-all text-soft">{r.customer_email}</span>
                      {r.booking_id && (
                        <Link to={`/admin/bookings?q=${r.booking_id}`} className="link">
                          <BookingNumber id={r.booking_id} />
                        </Link>
                      )}
                    </>
                  )
                },
                {
                  header: t('booking.orderNumber'),
                  cell: (r) => (
                    <>
                      <span className="break-all">{r.order_id}</span>
                      <span className="block type-small text-soft">{r.payment_type}</span>
                    </>
                  )
                },
                { header: t('admin.reason'), cell: (r) => reason(r.reason) },
                {
                  header: t('common.status'),
                  cell: (r) => (
                    <>
                      <Status plain tone={refundTones[r.status]}>{t(`admin.refundStatus.${r.status}`)}</Status>
                      {r.reference && <span className="block type-small">{r.reference}</span>}
                      {r.last_error && r.status !== 'succeeded' && <span className="block type-small text-soft">{r.last_error}</span>}
                    </>
                  )
                },
                { header: t('admin.amount'), numeric: true, cell: (r) => rupiah(r.amount) },
                {
                  header: t('common.actions'),
                  cell: (r) =>
                    r.status === 'manual_required' ? (
                      <span className="flex flex-wrap items-center gap-x-5 gap-y-1">
                        <Button size="sm" onClick={() => setTarget({ refund: r, action: 'settle' })}>
                          {t('admin.settle')}
                        </Button>
                        <Button size="sm" variant="secondary" busy={retry.isPending && retry.variables.params.path.refundId === r.id} onClick={() => retry.mutate({ params: { path: { refundId: r.id } } })}>
                          {t('common.retry')}
                        </Button>
                        <Button size="sm" variant="remove" onClick={() => setTarget({ refund: r, action: 'dismiss' })}>
                          {t('admin.dismiss')}
                        </Button>
                      </span>
                    ) : (
                      '–'
                    )
                }
              ]}
            />
          </>
        )}
      </ListPage>
      {target?.action === 'settle' && (
        <ReasonDialog
          title={t('admin.settleTitle', { amount: rupiah(target.refund.amount) })}
          description={t('admin.settleBody', { name: target.refund.customer_name || target.refund.customer_email })}
          confirm={t('admin.settle')}
          label={t('admin.reference')}
          busy={settle.isPending}
          error={settle.error}
          onClose={() => setTarget(null)}
          onConfirm={(reference) => settle.mutate({ params: { path: { refundId: target.refund.id } }, body: { reference: reference.slice(0, 255) } })}
        />
      )}
      {target?.action === 'dismiss' && (
        <ReasonDialog
          title={t('admin.dismissTitle', { amount: rupiah(target.refund.amount) })}
          description={t('admin.dismissBody')}
          confirm={t('admin.dismiss')}
          label={t('admin.note')}
          busy={dismiss.isPending}
          error={dismiss.error}
          onClose={() => setTarget(null)}
          onConfirm={(note) => dismiss.mutate({ params: { path: { refundId: target.refund.id } }, body: { note: note.slice(0, 255) } })}
        />
      )}
    </>
  );
}

export function AdminReviewsPage() {
  const { t } = useTranslation();
  const { values, page, set } = useListParams('status', 'rating');
  const status = (['published', 'hidden'] as const).find((s) => s === values.status);
  const rating = [1, 2, 3, 4, 5].find((n) => String(n) === values.rating);
  const query = api.useQuery('get', '/api/admin/reviews', { params: { query: { status, rating, page, limit: 20 } } });
  const [hiding, setHiding] = useState<string | null>(null);
  const moderate = api.useMutation('post', '/api/admin/reviews/{reviewId}/moderate', {
    onSuccess: () => {
      setHiding(null);
      toast.success(t('common.saved'));
      refresh();
    }
  });
  return (
    <>
      <ListPage
        title={t('admin.nav.reviews')}
        query={query}
        rows={query.data?.reviews}
        onPage={(p) => set({ page: String(p) })}
        filters={
          <>
            <Choice label={t('common.status')} value={status} options={[['published', t('admin.published')] as const, ['hidden', t('admin.hidden')] as const]} onChange={(v) => set({ status: v })} />
            <Choice label={t('provider.rating')} value={values.rating} options={[1, 2, 3, 4, 5].map((n) => [String(n), t('review.stars', { count: n })] as const)} onChange={(v) => set({ rating: v })} />
          </>
        }
      >
        {(rows) => (
          <>
            {!hiding && <ErrorAlert error={moderate.error} className="mb-4" />}
            <ul className="border-t-2 border-print">
              {rows.map((r) => (
                <li key={r.id} className="grid gap-1.5 border-b py-4">
                  <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
                    <Stars value={r.rating} />
                    <Link to={`/admin/providers/${r.provider_id}`} className="link">
                      {r.provider_name}
                    </Link>
                    <span className="type-small text-soft">
                      {r.author_name || t('review.someone')}, {formatInstant(r.created_at)}
                    </span>
                    {r.status === 'hidden' && <Status plain tone="bad">{t('admin.hidden')}</Status>}
                  </div>
                  {r.comment && <p className="measure whitespace-pre-line">{r.comment}</p>}
                  {r.hidden_reason && (
                    <p className="type-small text-soft">
                      {t('admin.reason')}: {r.hidden_reason}
                    </p>
                  )}
                  <div>
                    {r.status === 'published' ? (
                      <Button size="sm" variant="remove" onClick={() => setHiding(r.id)}>
                        {t('admin.hide')}
                      </Button>
                    ) : (
                      <Button size="sm" variant="secondary" busy={moderate.isPending} onClick={() => moderate.mutate({ params: { path: { reviewId: r.id } }, body: { hide: false } })}>
                        {t('admin.publish')}
                      </Button>
                    )}
                  </div>
                </li>
              ))}
            </ul>
          </>
        )}
      </ListPage>
      {hiding && (
        <ReasonDialog
          title={t('admin.hideTitle')}
          description={t('admin.hideBody')}
          confirm={t('admin.hide')}
          label={t('admin.reason')}
          busy={moderate.isPending}
          error={moderate.error}
          onClose={() => setHiding(null)}
          onConfirm={(reason) => moderate.mutate({ params: { path: { reviewId: hiding } }, body: { hide: true, reason } })}
        />
      )}
    </>
  );
}

const deliveryStatuses: Schemas['NotificationStatus'][] = ['dead_letter', 'retry', 'pending', 'processing', 'sent', 'skipped', 'suppressed'];
const deliveryTones: Partial<Record<Schemas['NotificationStatus'], Tone>> = { dead_letter: 'bad', retry: 'open', pending: 'open', processing: 'open', sent: 'good' };

export function AdminNotificationsPage() {
  const { t } = useTranslation();
  const { values, page, set } = useListParams('status');
  const status = deliveryStatuses.find((s) => s === values.status);
  const query = api.useQuery('get', '/api/admin/notifications', { params: { query: { status, page, limit: 20 } } });
  const retry = api.useMutation('post', '/api/admin/notifications/{notificationId}/retry', {
    onSuccess: () => {
      toast.success(t('admin.queued'));
      refresh();
    }
  });
  return (
    <ListPage
      title={t('admin.nav.notifications')}
      hint={t('admin.notificationsHint')}
      query={query}
      rows={query.data?.notifications}
      onPage={(p) => set({ page: String(p) })}
      filters={<Choice label={t('common.status')} value={status} options={deliveryStatuses.map((s) => [s, t(`admin.delivery.${s}`)] as const)} onChange={(v) => set({ status: v })} />}
    >
      {(rows) => (
        <>
          <ErrorAlert error={retry.error} className="mb-4" />
          <DataTable
            caption={t('admin.nav.notifications')}
            rows={rows}
            rowKey={(n) => n.id}
            columns={[
              { header: t('admin.message'), cell: (n) => (
                  <>
                    <code className="type-small break-all">{n.type}</code>
                    {n.channel === 'whatsapp' && <span className="block type-small">WhatsApp</span>}
                  </>
                ) },
              { header: t('admin.recipient'), cell: (n) => <span className="break-all">{n.recipient_email || '–'}</span> },
              {
                header: t('common.status'),
                cell: (n) => (
                  <>
                    <Status plain tone={deliveryTones[n.status]}>{t(`admin.delivery.${n.status}`)}</Status>
                    {n.last_error && n.status !== 'sent' && <span className="block type-small text-soft">{n.last_error}</span>}
                  </>
                )
              },
              { header: t('admin.attempts'), numeric: true, cell: (n) => count(n.attempts) },
              { header: t('admin.createdAt'), cell: (n) => formatInstant(n.created_at) },
              {
                header: t('common.actions'),
                cell: (n) =>
                  n.status === 'dead_letter' ? (
                    <Button size="sm" variant="secondary" busy={retry.isPending && retry.variables.params.path.notificationId === n.id} onClick={() => retry.mutate({ params: { path: { notificationId: n.id } } })}>
                      {t('common.retry')}
                    </Button>
                  ) : (
                    '–'
                  )
              }
            ]}
          />
        </>
      )}
    </ListPage>
  );
}

const categorySchema = z.object({
  slug: z.string().regex(/^[a-z0-9]+(-[a-z0-9]+)*$/, 'slug').max(60, 'tooLong'),
  name_id: requiredText(80),
  name_en: requiredText(80),
  sort_order: z.string().regex(/^\d{1,4}$/, 'required'),
  is_active: z.boolean()
});

function CategoryDialog({ category, onClose }: { category: Schemas['AdminCategory'] | null; onClose: () => void }) {
  const { t } = useTranslation();
  const fieldError = useFieldError();
  const form = useZodForm(categorySchema, {
    slug: category?.slug ?? '',
    name_id: category?.name_id ?? '',
    name_en: category?.name_en ?? '',
    sort_order: String(category?.sort_order ?? 100),
    is_active: category?.is_active ?? true
  });
  const done = {
    onSuccess: () => {
      toast.success(t('common.saved'));
      void refreshPaths('/api/admin', '/api/categories');
      onClose();
    }
  };
  const create = api.useMutation('post', '/api/admin/categories', done);
  const update = api.useMutation('put', '/api/admin/categories/{categoryId}', done);
  const { errors } = form.formState;
  return (
    <Dialog open onClose={onClose} title={category ? t('admin.editCategory') : t('admin.newCategory')}>
      <form
        noValidate
        className="grid gap-5"
        onSubmit={form.handleSubmit((v) => {
          const body = { ...v, sort_order: Number(v.sort_order) };
          if (category) update.mutate({ params: { path: { categoryId: category.id } }, body });
          else create.mutate({ body });
        })}
      >
        <Field label={t('admin.nameId')} error={fieldError(errors.name_id)}>
          {(p) => <Input {...p} {...form.register('name_id')} />}
        </Field>
        <Field label={t('admin.nameEn')} error={fieldError(errors.name_en)}>
          {(p) => <Input {...p} lang="en" {...form.register('name_en')} />}
        </Field>
        <Field label={t('admin.slug')} hint={t('admin.slugHint')} error={fieldError(errors.slug)}>
          {(p) => <Input {...p} readOnly={Boolean(category)} {...form.register('slug')} />}
        </Field>
        <Field label={t('admin.sortOrder')} hint={t('admin.sortOrderHint')} error={fieldError(errors.sort_order)}>
          {(p) => <Input {...p} inputMode="numeric" {...form.register('sort_order')} />}
        </Field>
        <Checkbox label={t('admin.categoryActive')} {...form.register('is_active')} />
        <ErrorAlert error={create.error ?? update.error} />
        <Button type="submit" busy={create.isPending || update.isPending}>
          {t('common.save')}
        </Button>
      </form>
    </Dialog>
  );
}

export function AdminCategoriesPage() {
  const { t } = useTranslation();
  const { page, set } = useListParams();
  const query = api.useQuery('get', '/api/admin/categories', { params: { query: { page, limit: 50 } } });
  const [editing, setEditing] = useState<Schemas['AdminCategory'] | 'new' | null>(null);
  return (
    <>
      <ListPage
        title={t('admin.nav.categories')}
        hint={t('admin.categoriesHint')}
        query={query}
        rows={query.data?.categories}
        onPage={(p) => set({ page: String(p) })}
        action={
          <Button onClick={() => setEditing('new')}>{t('admin.newCategory')}</Button>
        }
      >
        {(rows) => (
          <DataTable
            caption={t('admin.nav.categories')}
            rows={rows}
            rowKey={(c) => c.id}
            columns={[
              { header: t('admin.nameId'), cell: (c) => <span className="font-bold">{c.name_id}</span> },
              { header: t('admin.nameEn'), cell: (c) => c.name_en },
              { header: t('common.status'), cell: (c) => <Status plain tone={c.is_active ? 'good' : 'neutral'}>{c.is_active ? t('admin.active') : t('admin.inactive')}</Status> },
              { header: t('admin.nav.providers'), numeric: true, cell: (c) => count(c.provider_count) },
              {
                header: t('common.actions'),
                cell: (c) => (
                  <Button size="sm" variant="quiet" aria-label={t('provider.editNamed', { name: c.name_id })} onClick={() => setEditing(c)}>
                    {t('common.edit')}
                  </Button>
                )
              }
            ]}
          />
        )}
      </ListPage>
      {editing && <CategoryDialog category={editing === 'new' ? null : editing} onClose={() => setEditing(null)} />}
    </>
  );
}

export function AdminAuditPage() {
  const { t } = useTranslation();
  const { values, page, set } = useListParams('q', 'from', 'to');
  const query = api.useQuery('get', '/api/admin/audit', { params: { query: { ...values, page, limit: 50 } } });
  return (
    <ListPage
      title={t('admin.nav.audit')}
      hint={t('admin.auditHint')}
      query={query}
      rows={query.data?.audit}
      onPage={(p) => set({ page: String(p) })}
      filters={
        <>
          <SearchField value={values.q} onChange={(q) => set({ q })} placeholder={t('admin.searchAudit')} />
          <DateField label={t('common.from')} value={values.from} onChange={(from) => set({ from })} />
          <DateField label={t('common.to')} value={values.to} onChange={(to) => set({ to })} />
        </>
      }
    >
      {(rows) => (
        <DataTable
          caption={t('admin.nav.audit')}
          rows={rows}
          rowKey={(a) => a.id}
          columns={[
            { header: t('admin.time'), cell: (a) => formatInstant(a.created_at) },
            { header: t('admin.actor'), cell: (a) => <span className="break-all">{a.actor_email}</span> },
            { header: t('admin.action'), cell: (a) => <code className="type-small break-all">{a.action}</code> },
            { header: t('admin.target'), cell: (a) => <code className="type-small break-all">{a.target}</code> },
            { header: t('admin.details'), cell: (a) => a.details || '–' }
          ]}
        />
      )}
    </ListPage>
  );
}
