import { useMutation } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useSearchParams } from 'react-router';
import { toast } from 'sonner';
import { z } from 'zod';
import { CalendarCard } from './calendar-card';
import { api, download, type Schemas } from '@/api/client';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/dialog';
import { Alert, EmptyState, ErrorAlert, Loading, LoadError } from '@/components/ui/feedback';
import { Field, Input, PasswordInput, Select, SwitchRow } from '@/components/ui/form';
import { PageHeader, Pagination, Section } from '@/components/ui/layout';
import { Mark } from '@/components/ui/mark';
import { VerifyNotice } from '@/features/auth/verify-notice';
import { ProviderList } from '@/features/discovery/provider-list';
import { cn } from '@/lib/cn';
import { applyServerErrors, optionalPhone, requiredText, useFieldError, useZodForm } from '@/lib/forms';
import { useFeatures } from '@/lib/features';
import { formatInstant } from '@/lib/format';
import { useInstall } from '@/lib/install';
import { changeLanguage } from '@/lib/i18n';
import { usePageMeta } from '@/lib/page';
import { refreshPaths } from '@/lib/query';
import { endSession, setAccount, useSession } from '@/lib/session';

export function FavoritesPage() {
  const { t } = useTranslation();
  usePageMeta({ title: t('nav.favorites') });
  const [page, setPage] = useState(1);
  const { data, error, isPending, refetch } = api.useQuery('get', '/api/favorites', { params: { query: { page, limit: 12 } } });
  return (
    <main className="sheet max-w-[58rem] pt-8 sm:pt-12">
      <PageHeader title={t('nav.favorites')} />
      {isPending && <Loading rows={4} className="h-21" />}
      {error && <LoadError error={error} retry={() => void refetch()} />}
      {data && data.providers.length === 0 && (
        <EmptyState
          title={t('account.noFavorites')}
          action={
            <Button asChild>
              <Link to="/search">{t('status.findProvider')}</Link>
            </Button>
          }
        >
          {t('account.noFavoritesHint')}
        </EmptyState>
      )}
      {data && data.providers.length > 0 && <ProviderList providers={data.providers} />}
      {data && <Pagination meta={data.pagination} onPage={setPage} />}
    </main>
  );
}

export function NotificationsPage() {
  const { t } = useTranslation();
  usePageMeta({ title: t('nav.notifications') });
  const [params, setParams] = useSearchParams();
  const page = Number(params.get('page')) || 1;
  const { data, error, isPending, refetch } = api.useQuery('get', '/api/notifications', { params: { query: { page, limit: 20 } } });
  const read = api.useMutation('post', '/api/notifications/read', { onSuccess: () => void refreshPaths('/api/notifications') });
  return (
    <main className="sheet max-w-[46rem] pt-8 sm:pt-12">
      <PageHeader
        title={t('nav.notifications')}
        action={
          data &&
          data.unread > 0 && (
            <Button variant="secondary" size="sm" busy={read.isPending} onClick={() => read.mutate({ body: {} })}>
              {t('account.markAllRead')}
            </Button>
          )
        }
      />
      {isPending && <Loading rows={5} className="h-24" />}
      {error && <LoadError error={error} retry={() => void refetch()} />}
      {data?.notifications.length === 0 && <EmptyState title={t('account.noNotifications')}>{t('account.noNotificationsHint')}</EmptyState>}
      {data && data.notifications.length > 0 && (
        <ul className="border-t-2 border-print">
          {data.notifications.map((n) => (
            <li key={n.id} className="group relative grid grid-cols-[1.25rem_1fr] items-start gap-x-4 border-b py-4 hover:bg-tint">
              {/* Unread is a box nobody has ticked yet. */}
              <Mark kind={n.is_read ? 'tick' : 'empty'} className={cn('mt-0.5 size-5', n.is_read ? 'text-rule-strong' : 'text-pen')} />
              <div className="min-w-0">
                <h2 className={cn(n.is_read ? 'font-[480]' : 'font-[680]')}>
                  {n.link ? (
                    <Link to={n.link} viewTransition className="group-hover:text-pen after:absolute after:inset-0" onClick={() => !n.is_read && read.mutate({ body: { ids: [n.id] } })}>
                      {n.title}
                    </Link>
                  ) : (
                    n.title
                  )}
                  {!n.is_read && <span className="sr-only"> ({t('account.unread')})</span>}
                </h2>
                {n.when && <p>{n.when}</p>}
                {n.body && <p className="text-soft">{n.body}</p>}
                <p className="pt-0.5 text-[0.9375rem] text-soft">{formatInstant(n.created_at)}</p>
              </div>
            </li>
          ))}
        </ul>
      )}
      {data && <Pagination meta={data.pagination} onPage={(p) => setParams({ page: String(p) })} />}
    </main>
  );
}

const profileSchema = z.object({ name: requiredText(), phone: optionalPhone, locale: z.enum(['id', 'en']) });

function ProfileCard({ account }: { account: Schemas['Account'] }) {
  const { t } = useTranslation();
  const fieldError = useFieldError();
  const form = useZodForm(profileSchema, { name: account.name, phone: account.phone, locale: account.locale });
  const save = api.useMutation('put', '/api/me', {
    onSuccess: ({ user }) => {
      setAccount(user);
      form.reset({ name: user.name, phone: user.phone, locale: user.locale });
      void changeLanguage(user.locale).then(() => toast.success(t('common.saved')));
    },
    onError: (error: unknown) => void applyServerErrors(error, form)
  });
  const { errors, isDirty } = form.formState;
  return (
    <Section title={t('account.profile')}>
      <form
        noValidate
        className="grid gap-6"
        onSubmit={form.handleSubmit((values) => save.mutate({ body: { ...values, email_reminders: account.email_reminders, email_review_requests: account.email_review_requests } }))}
      >
        <Field label={t('auth.email')}>{(p) => <Input {...p} value={account.email} disabled />}</Field>
        <Field label={t('auth.name')} error={fieldError(errors.name)}>
          {(p) => <Input {...p} autoComplete="name" {...form.register('name')} />}
        </Field>
        <Field label={t('booking.phone')} optional hint={t('account.phoneHint')} error={fieldError(errors.phone)}>
          {(p) => <Input {...p} type="tel" autoComplete="tel" {...form.register('phone')} />}
        </Field>
        <Field label={t('nav.language')} hint={t('account.languageHint')}>
          {(p) => (
            <Select {...p} {...form.register('locale')}>
              <option value="id">Bahasa Indonesia</option>
              <option value="en">English</option>
            </Select>
          )}
        </Field>
        <ErrorAlert error={save.error} />
        <Button type="submit" className="justify-self-start" disabled={!isDirty} busy={save.isPending}>
          {t('common.save')}
        </Button>
      </form>
    </Section>
  );
}

function EmailCard({ account }: { account: Schemas['Account'] }) {
  const { t } = useTranslation();
  const features = useFeatures();
  const save = api.useMutation('put', '/api/me', { onSuccess: ({ user }) => setAccount(user) });
  const change = (next: Partial<Schemas['AccountSettings']>) =>
    save.mutate({
      body: { name: account.name, phone: account.phone, locale: account.locale, email_reminders: account.email_reminders, email_review_requests: account.email_review_requests, ...next }
    });
  return (
    <Section title={t('account.emails')}>
      <p className="measure -mb-3 text-soft">{t('account.emailsHint')}</p>
      <SwitchRow label={t('account.reminders')} hint={t('account.remindersHint')} checked={account.email_reminders} disabled={save.isPending} onChange={(v) => change({ email_reminders: v })} />
      <SwitchRow label={t('account.reviewRequests')} hint={t('account.reviewRequestsHint')} checked={account.email_review_requests} disabled={save.isPending} onChange={(v) => change({ email_review_requests: v })} />
      {features?.whatsapp_reminders && (
        <SwitchRow
          label={t('account.whatsapp')}
          hint={account.phone ? t('account.whatsappHint', { phone: account.phone }) : t('account.whatsappNoPhone')}
          checked={account.whatsapp_reminders}
          disabled={save.isPending || (!account.phone && !account.whatsapp_reminders)}
          onChange={(v) => change({ whatsapp_reminders: v })}
        />
      )}
      <ErrorAlert error={save.error} />
    </Section>
  );
}

function SecurityCard({ account }: { account: Schemas['Account'] }) {
  const { t } = useTranslation();
  return (
    <Section title={t('security.title')}>
      <p className="measure text-soft">{account.two_factor ? t('security.introOn') : t('security.introOff')}</p>
      <Button asChild variant="secondary" className="justify-self-start">
        <Link to="/account/security">{t('security.open')}</Link>
      </Button>
    </Section>
  );
}

/** Only where the browser says that the app can be installed. */
function InstallCard() {
  const { t } = useTranslation();
  const event = useInstall((s) => s.event);
  if (!event) return null;
  return (
    <Section title={t('install.title')}>
      <p className="measure text-soft">{t('install.body')}</p>
      <Button
        variant="secondary"
        className="justify-self-start"
        onClick={() => {
          useInstall.setState({ event: null }); // it can be used once
          void event.prompt();
        }}
      >
        {t('install.button')}
      </Button>
    </Section>
  );
}

function PrivacyCard({ account }: { account: Schemas['Account'] }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [open, setOpen] = useState(false);
  const [password, setPassword] = useState('');
  const save = useMutation({ mutationFn: () => download('/api/me/export', 'temu-in-data.json') });
  const remove = api.useMutation('delete', '/api/me', {
    onSuccess: () => {
      toast.success(t('account.deleted'));
      // First away from this private page, which would ask to sign in again.
      void Promise.resolve(navigate('/', { replace: true })).then(endSession);
    }
  });
  const close = () => {
    setOpen(false);
    setPassword('');
    remove.reset();
  };
  return (
    <Section title={t('account.data')}>
      <p className="measure text-soft">{t('account.dataHint')}</p>
      <ErrorAlert error={save.error} />
      <div className="flex flex-wrap items-center gap-x-6 gap-y-2">
        <Button variant="secondary" busy={save.isPending} onClick={() => save.mutate()}>
          {t('account.export')}
        </Button>
        <Button variant="dangerQuiet" onClick={() => setOpen(true)}>
          {t('account.delete')}
        </Button>
      </div>
      <ConfirmDialog
        open={open}
        onClose={close}
        title={t('account.deleteTitle')}
        confirm={t('account.deleteConfirm')}
        disabled={!password}
        busy={remove.isPending}
        onConfirm={() => remove.mutate({ body: { password } })}
      >
        <Alert tone="warning">{t('account.deleteBody')}</Alert>
        {account.has_password ? (
          <Field label={t('account.currentPassword')}>{(p) => <PasswordInput {...p} autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />}</Field>
        ) : (
          <p>
            {t('account.deleteNeedsPassword')}{' '}
            <Link to="/account/security" className="link">
              {t('security.open')}
            </Link>
          </p>
        )}
        <ErrorAlert error={remove.error} />
      </ConfirmDialog>
    </Section>
  );
}

export function AccountPage() {
  const { t } = useTranslation();
  usePageMeta({ title: t('nav.account') });
  const account = useSession((s) => s.account);
  if (!account) return null;
  return (
    <main className="sheet max-w-[46rem] pt-8 sm:pt-12">
      <PageHeader title={t('nav.account')} />
      <div className="grid gap-14">
        <VerifyNotice reason={t('auth.verify.reasonBooking')} />
        <ProfileCard account={account} />
        <EmailCard account={account} />
        <CalendarCard account={account} />
        <SecurityCard account={account} />
        <InstallCard />
        <PrivacyCard account={account} />
      </div>
    </main>
  );
}
