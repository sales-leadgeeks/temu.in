import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { z } from 'zod';
import { api } from '@/api/client';
import { Button } from '@/components/ui/button';
import { Alert, ErrorAlert, LoadError, Loading } from '@/components/ui/feedback';
import { Field, PasswordInput } from '@/components/ui/form';
import { Badge, Card, PageHeader } from '@/components/ui/layout';
import { describeDevice } from '@/lib/device';
import { newPassword, useFieldError, useZodForm } from '@/lib/forms';
import { formatInstant } from '@/lib/format';
import { usePageMeta } from '@/lib/page';
import { refreshPaths } from '@/lib/query';
import { useSession } from '@/lib/session';
import { GoogleCard } from './google-card';
import { TwoFactorCard } from './two-factor';

const passwordSchema = z.object({ current_password: z.string().min(1, 'required'), new_password: newPassword });

function PasswordCard() {
  const { t } = useTranslation();
  const fieldError = useFieldError();
  const form = useZodForm(passwordSchema, { current_password: '', new_password: '' });
  const change = api.useMutation('put', '/api/me/password', {
    onSuccess: () => {
      form.reset();
      toast.success(t('account.passwordChanged'));
      void refreshPaths('/api/me/sessions', '/api/me/calendar-feeds');
    }
  });
  const { errors } = form.formState;
  return (
    <Card>
      <h2 className="mb-4 text-xl font-bold">{t('account.password')}</h2>
      <form noValidate className="grid gap-4" onSubmit={form.handleSubmit((body) => change.mutate({ body }))}>
        <Field label={t('account.currentPassword')} error={fieldError(errors.current_password)}>
          {(p) => <PasswordInput {...p} autoComplete="current-password" {...form.register('current_password')} />}
        </Field>
        <Field label={t('auth.newPassword')} hint={t('auth.passwordHint')} error={fieldError(errors.new_password)}>
          {(p) => <PasswordInput {...p} autoComplete="new-password" {...form.register('new_password')} />}
        </Field>
        <ErrorAlert error={change.error} />
        <Button type="submit" className="justify-self-start" busy={change.isPending}>
          {t('account.changePassword')}
        </Button>
      </form>
    </Card>
  );
}

function DevicesCard() {
  const { t } = useTranslation();
  const { data, error, isPending, refetch } = api.useQuery('get', '/api/me/sessions');
  const done = {
    onSuccess: () => {
      toast.success(t('devices.ended'));
      void refreshPaths('/api/me/sessions');
    }
  };
  const end = api.useMutation('delete', '/api/me/sessions/{sessionId}', done);
  const endOthers = api.useMutation('delete', '/api/me/sessions', done);
  return (
    <Card className="grid gap-4">
      <div>
        <h2 className="text-xl font-bold">{t('devices.title')}</h2>
        <p className="text-ink-soft">{t('devices.intro')}</p>
      </div>
      {isPending && <Loading rows={2} />}
      {error && <LoadError error={error} retry={() => void refetch()} />}
      {data && (
        <ul className="divide-y">
          {data.sessions.map((s) => {
            const name = describeDevice(s.user_agent) || t('devices.unknown');
            return (
              <li key={s.id} className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 py-3">
                <span className="min-w-0 flex-1 basis-52">
                  <span className="font-semibold">{name}</span>
                  <span className="block text-sm break-words text-ink-soft">{t('devices.used', { when: formatInstant(s.last_used_at), ip: s.ip || '–' })}</span>
                </span>
                {s.current ? (
                  <Badge tone="good">{t('devices.current')}</Badge>
                ) : (
                  <Button size="sm" variant="secondary" busy={end.isPending && end.variables.params.path.sessionId === s.id} onClick={() => end.mutate({ params: { path: { sessionId: s.id } } })}>
                    {t('devices.end')}
                    <span className="sr-only">{name}</span>
                  </Button>
                )}
              </li>
            );
          })}
        </ul>
      )}
      <ErrorAlert error={end.error ?? endOthers.error} />
      {data && data.sessions.length > 1 && (
        <Button variant="dangerQuiet" className="justify-self-start" busy={endOthers.isPending} onClick={() => endOthers.mutate({})}>
          {t('devices.endOthers')}
        </Button>
      )}
    </Card>
  );
}

/** For accounts made with Google. Following the link in the email creates the password. */
function NoPasswordCard({ email }: { email: string }) {
  const { t } = useTranslation();
  const send = api.useMutation('post', '/api/auth/forgot-password');
  return (
    <Card className="grid gap-4">
      <h2 className="text-xl font-bold">{t('account.password')}</h2>
      <p className="text-ink-soft">{t('security.noPassword')}</p>
      {send.isSuccess ? (
        <Alert tone="success">{t('security.passwordSent', { email })}</Alert>
      ) : (
        <Button variant="secondary" className="justify-self-start" busy={send.isPending} onClick={() => send.mutate({ body: { email } })}>
          {t('security.createPassword')}
        </Button>
      )}
      <ErrorAlert error={send.error} />
    </Card>
  );
}

export function SecurityPage() {
  const { t } = useTranslation();
  usePageMeta({ title: t('security.title') });
  const account = useSession((s) => s.account);
  if (!account) return null;
  return (
    <main className="mx-auto max-w-2xl px-4 py-8">
      <PageHeader title={t('security.title')} back={{ to: '/account', label: t('nav.account') }} />
      <div className="grid gap-4">
        {account.has_password ? <PasswordCard /> : <NoPasswordCard email={account.email} />}
        {account.has_password && <TwoFactorCard />}
        <GoogleCard account={account} />
        <DevicesCard />
      </div>
    </main>
  );
}
