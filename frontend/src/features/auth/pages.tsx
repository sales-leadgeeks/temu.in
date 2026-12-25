import { useEffect, useRef, useState, type ReactNode } from 'react';
import { useTranslation, Trans } from 'react-i18next';
import { Link, Navigate, useNavigate, useSearchParams } from 'react-router';
import { z } from 'zod';
import { api } from '@/api/client';
import { errorCode } from '@/api/errors';
import { Button } from '@/components/ui/button';
import { Alert, ErrorAlert, PageLoading } from '@/components/ui/feedback';
import { Field, Input, PasswordInput } from '@/components/ui/form';
import { email, newPassword, requiredText, useFieldError, useZodForm } from '@/lib/forms';
import { currentLanguage } from '@/lib/i18n';
import { usePageMeta } from '@/lib/page';
import { reloadAccount, signedIn, useSession } from '@/lib/session';
import { GoogleSignIn } from './google';
import { safeNext, withNext } from './next';
import { VerifyNotice } from './verify-notice';

function AuthPage({ title, intro, children }: { title: string; intro?: ReactNode; children: ReactNode }) {
  usePageMeta({ title });
  return (
    <main className="mx-auto grid w-full max-w-md gap-6 px-4 py-10 sm:py-16">
      <div>
        <h1 className="text-3xl font-extrabold tracking-tight">{title}</h1>
        {intro && <p className="mt-2 text-ink-soft">{intro}</p>}
      </div>
      {children}
    </main>
  );
}

const textLink = 'font-semibold text-brand hover:underline';

const loginSchema = z.object({ email, password: z.string().min(1, 'required'), code: z.string() });

// The password was right; what is missing or wrong is the second factor.
const needsCode = new Set(['two_factor_required', 'two_factor_invalid']);

export function LoginPage() {
  const { t } = useTranslation();
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const status = useSession((s) => s.status);
  const [askCode, setAskCode] = useState(false);
  const form = useZodForm(loginSchema, { email: '', password: '', code: '' });
  const fieldError = useFieldError();
  const login = api.useMutation('post', '/api/auth/login', {
    onSuccess: (data) => {
      signedIn(data);
      void navigate(safeNext(params), { replace: true });
    },
    onError: (error: unknown) => {
      if (errorCode(error) !== 'rate_limited') setAskCode(needsCode.has(errorCode(error)));
    }
  });
  const { setFocus } = form;
  useEffect(() => {
    if (askCode) setFocus('code');
  }, [askCode, setFocus]);
  if (status === 'loading') return <PageLoading />;
  if (status === 'user') return <Navigate to={safeNext(params)} replace />;
  const { errors } = form.formState;
  if (askCode) {
    return (
      <AuthPage title={t('twoFactor.title')} intro={t('twoFactor.signIn')}>
        <form noValidate className="grid gap-4" onSubmit={form.handleSubmit((body) => login.mutate({ body }))}>
          {errorCode(login.error) !== 'two_factor_required' && <ErrorAlert error={login.error} />}
          <Field label={t('twoFactor.code')} hint={t('twoFactor.anyCodeHint')}>
            {(p) => <Input {...p} autoComplete="one-time-code" autoCapitalize="characters" spellCheck={false} {...form.register('code')} />}
          </Field>
          <Button type="submit" size="lg" busy={login.isPending}>
            {t('auth.login.submit')}
          </Button>
          <Button
            variant="quiet"
            onClick={() => {
              form.setValue('code', '');
              login.reset();
              setAskCode(false);
            }}
          >
            {t('common.back')}
          </Button>
        </form>
      </AuthPage>
    );
  }
  return (
    <AuthPage title={t('auth.login.title')} intro={params.has('next') ? t('auth.login.toContinue') : undefined}>
      <GoogleSignIn label={t('google.signIn')} />
      <form noValidate className="grid gap-4" onSubmit={form.handleSubmit((body) => login.mutate({ body }))}>
        <ErrorAlert error={login.error} />
        <Field label={t('auth.email')} error={fieldError(errors.email)}>
          {(p) => <Input {...p} type="email" autoComplete="email" {...form.register('email')} />}
        </Field>
        <Field label={t('auth.password')} error={fieldError(errors.password)}>
          {(p) => <PasswordInput {...p} autoComplete="current-password" {...form.register('password')} />}
        </Field>
        <Button type="submit" size="lg" busy={login.isPending}>
          {t('auth.login.submit')}
        </Button>
        <Link to="/forgot-password" className={textLink}>
          {t('auth.login.forgot')}
        </Link>
      </form>
      <p>
        {t('auth.login.noAccount')}{' '}
        <Link to={withNext('/register', params)} className={textLink}>
          {t('auth.login.register')}
        </Link>
      </p>
    </AuthPage>
  );
}

const registerSchema = z.object({ name: requiredText(), email, password: newPassword });

export function RegisterPage() {
  const { t } = useTranslation();
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const status = useSession((s) => s.status);
  const form = useZodForm(registerSchema, { name: '', email: '', password: '' });
  const fieldError = useFieldError();
  const register = api.useMutation('post', '/api/auth/register', {
    onSuccess: (data) => {
      signedIn(data);
      void navigate(safeNext(params, '/verify-email'), { replace: true });
    }
  });
  if (status === 'loading') return <PageLoading />;
  if (status === 'user' && register.isIdle) return <Navigate to={safeNext(params)} replace />;
  const { errors } = form.formState;
  return (
    <AuthPage title={t('auth.register.title')} intro={t('auth.register.intro')}>
      <GoogleSignIn label={t('google.signUp')} />
      <form noValidate className="grid gap-4" onSubmit={form.handleSubmit((body) => register.mutate({ body: { ...body, locale: currentLanguage() } }))}>
        <ErrorAlert error={register.error} />
        <Field label={t('auth.name')} error={fieldError(errors.name)}>
          {(p) => <Input {...p} autoComplete="name" {...form.register('name')} />}
        </Field>
        <Field label={t('auth.email')} hint={t('auth.register.emailHint')} error={fieldError(errors.email)}>
          {(p) => <Input {...p} type="email" autoComplete="email" {...form.register('email')} />}
        </Field>
        <Field label={t('auth.password')} hint={t('auth.passwordHint')} error={fieldError(errors.password)}>
          {(p) => <PasswordInput {...p} autoComplete="new-password" {...form.register('password')} />}
        </Field>
        <p className="text-sm text-ink-soft">
          <Trans i18nKey="auth.register.consent" components={{ terms: <Link to="/terms" className={textLink} />, privacy: <Link to="/privacy" className={textLink} /> }} />
        </p>
        <Button type="submit" size="lg" busy={register.isPending}>
          {t('auth.register.submit')}
        </Button>
      </form>
      <p>
        {t('auth.register.haveAccount')}{' '}
        <Link to={withNext('/login', params)} className={textLink}>
          {t('auth.register.login')}
        </Link>
      </p>
    </AuthPage>
  );
}

export function ForgotPasswordPage() {
  const { t } = useTranslation();
  const form = useZodForm(z.object({ email }), { email: '' });
  const fieldError = useFieldError();
  const forgot = api.useMutation('post', '/api/auth/forgot-password');
  return (
    <AuthPage title={t('auth.forgot.title')} intro={t('auth.forgot.intro')}>
      {forgot.isSuccess ? (
        <Alert tone="success" title={t('auth.forgot.sentTitle')}>
          {t('auth.forgot.sentBody', { email: form.getValues('email') })}
        </Alert>
      ) : (
        <form noValidate className="grid gap-4" onSubmit={form.handleSubmit((body) => forgot.mutate({ body }))}>
          <ErrorAlert error={forgot.error} />
          <Field label={t('auth.email')} error={fieldError(form.formState.errors.email)}>
            {(p) => <Input {...p} type="email" autoComplete="email" {...form.register('email')} />}
          </Field>
          <Button type="submit" size="lg" busy={forgot.isPending}>
            {t('auth.forgot.submit')}
          </Button>
        </form>
      )}
      <Link to="/login" className={textLink}>
        {t('auth.backToLogin')}
      </Link>
    </AuthPage>
  );
}

export function ResetPasswordPage() {
  const { t } = useTranslation();
  const [params] = useSearchParams();
  const token = params.get('token') ?? '';
  const form = useZodForm(z.object({ password: newPassword }), { password: '' });
  const fieldError = useFieldError();
  const reset = api.useMutation('post', '/api/auth/reset-password');
  let body: ReactNode;
  if (!token) {
    body = <Alert tone="error">{t('errors.token_invalid')}</Alert>;
  } else if (reset.isSuccess) {
    body = (
      <>
        <Alert tone="success" title={t('auth.reset.doneTitle')}>
          {t('auth.reset.doneBody')}
        </Alert>
        <Button asChild size="lg">
          <Link to="/login">{t('auth.login.submit')}</Link>
        </Button>
      </>
    );
  } else {
    body = (
      <form noValidate className="grid gap-4" onSubmit={form.handleSubmit(({ password }) => reset.mutate({ body: { token, password } }))}>
        <ErrorAlert error={reset.error} />
        <Field label={t('auth.newPassword')} hint={t('auth.passwordHint')} error={fieldError(form.formState.errors.password)}>
          {(p) => <PasswordInput {...p} autoComplete="new-password" {...form.register('password')} />}
        </Field>
        <Button type="submit" size="lg" busy={reset.isPending}>
          {t('auth.reset.submit')}
        </Button>
      </form>
    );
  }
  return (
    <AuthPage title={t('auth.reset.title')}>
      {body}
      {!reset.isSuccess && (
        <Link to="/forgot-password" className={textLink}>
          {t('auth.reset.newLink')}
        </Link>
      )}
    </AuthPage>
  );
}

export function VerifyEmailPage() {
  const { t } = useTranslation();
  const [params] = useSearchParams();
  const token = params.get('token');
  const { status, account } = useSession();
  const verify = api.useMutation('post', '/api/auth/verify-email', {
    onSuccess: () => (useSession.getState().status === 'user' ? reloadAccount() : undefined)
  });
  const { mutate } = verify;
  const sent = useRef(false);
  useEffect(() => {
    // The session has to be back first, so the account can be updated.
    if (!token || sent.current || status === 'loading') return;
    sent.current = true;
    mutate({ body: { token } });
  }, [token, status, mutate]);

  if (token && (verify.isPending || verify.isIdle)) return <PageLoading />;
  if (verify.isSuccess || account?.is_verified) {
    return (
      <AuthPage title={t('auth.verify.doneTitle')} intro={t('auth.verify.doneBody')}>
        <Button asChild size="lg">
          <Link to={status === 'user' ? '/search' : '/login'}>{status === 'user' ? t('auth.verify.find') : t('auth.login.submit')}</Link>
        </Button>
      </AuthPage>
    );
  }
  return (
    <AuthPage title={t('auth.verify.title')}>
      <ErrorAlert error={verify.error} />
      {account ? (
        <VerifyNotice reason={t('auth.verify.reasonBooking')} />
      ) : (
        <Link to="/login?next=/verify-email" className={textLink}>
          {t('auth.verify.signInFirst')}
        </Link>
      )}
    </AuthPage>
  );
}
