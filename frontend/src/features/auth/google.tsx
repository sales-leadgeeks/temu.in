import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useSearchParams } from 'react-router';
import { api } from '@/api/client';
import { errorCode } from '@/api/errors';
import { Button } from '@/components/ui/button';
import { Alert, ErrorAlert, PageLoading } from '@/components/ui/feedback';
import { Field, Input } from '@/components/ui/form';
import { currentLanguage } from '@/lib/i18n';
import { useFeatures } from '@/lib/features';
import { usePageMeta } from '@/lib/page';
import { signedIn, useSession } from '@/lib/session';
import { safeNext, withNext } from './next';

/** Google asks for its logo in these colours, on white. */
function GoogleLogo() {
  return (
    <svg viewBox="0 0 48 48" className="size-5" aria-hidden>
      <path fill="#EA4335" d="M24 9.5c3.54 0 6.71 1.22 9.21 3.6l6.85-6.85C35.9 2.38 30.47 0 24 0 14.62 0 6.51 5.38 2.56 13.22l7.98 6.19C12.43 13.72 17.74 9.5 24 9.5z" />
      <path fill="#4285F4" d="M46.98 24.55c0-1.57-.15-3.09-.38-4.55H24v9.02h12.94c-.58 2.96-2.26 5.48-4.78 7.18l7.73 6c4.51-4.18 7.09-10.36 7.09-17.65z" />
      <path fill="#FBBC05" d="M10.53 28.59c-.48-1.45-.76-2.99-.76-4.59s.27-3.14.76-4.59l-7.98-6.19C.92 16.46 0 20.12 0 24c0 3.88.92 7.54 2.56 10.78l7.97-6.19z" />
      <path fill="#34A853" d="M24 48c6.48 0 11.93-2.13 15.89-5.81l-7.73-6c-2.15 1.45-4.92 2.3-8.16 2.3-6.26 0-11.57-4.22-13.47-9.91l-7.98 6.19C6.51 42.62 14.62 48 24 48z" />
    </svg>
  );
}

export const googleButton = 'border-[#747775] bg-white text-[#1f1f1f] hover:bg-[#f2f2f2]';

/** Shown on the sign-in and sign-up pages when the server offers it. */
export function GoogleSignIn({ label }: { label: string }) {
  const { t } = useTranslation();
  const [params] = useSearchParams();
  const features = useFeatures();
  const start = api.useMutation('post', '/api/auth/google/start', { onSuccess: ({ url }) => window.location.assign(url) });
  if (!features?.google_sign_in) return null;
  return (
    <div className="grid gap-4">
      <Button variant="secondary" size="lg" className={googleButton} busy={start.isPending || start.isSuccess} onClick={() => start.mutate({ body: { next: params.get('next') ?? undefined, locale: currentLanguage() } })}>
        <GoogleLogo />
        {label}
      </Button>
      <ErrorAlert error={start.error} />
      <p className="flex items-center gap-3 text-sm text-ink-soft before:h-px before:flex-1 before:bg-line after:h-px after:flex-1 after:bg-line">{t('google.or')}</p>
    </div>
  );
}

const errors = ['google_failed', 'google_cancelled', 'google_unverified_email', 'google_use_password', 'google_taken', 'google_other_account'] as const;

export function useGoogleError(code: string | null): string | null {
  const { t } = useTranslation();
  if (!code) return null;
  return t(`errors.${errors.find((e) => e === code) ?? 'google_failed'}`);
}

/** Where the visit to Google ends: signs in, after the second factor if there is one. */
export function GoogleReturnPage() {
  const { t } = useTranslation();
  usePageMeta({ title: t('google.title') });
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const failed = useGoogleError(params.get('error'));
  const [code, setCode] = useState('');
  const [askCode, setAskCode] = useState(false);
  const complete = api.useMutation('post', '/api/auth/google/complete', {
    onSuccess: (data) => {
      signedIn(data);
      void navigate(safeNext(params), { replace: true });
    },
    onError: (error: unknown) => {
      if (['two_factor_required', 'two_factor_invalid'].includes(errorCode(error))) setAskCode(true);
    }
  });
  const started = useRef(false);
  const { mutate } = complete;
  // The app may still be trying to restore an older session. Its answer must not
  // arrive after this one.
  const restoring = useSession((s) => s.status === 'loading');
  useEffect(() => {
    if (failed || restoring || started.current) return;
    started.current = true;
    mutate({ body: {} });
  }, [failed, restoring, mutate]);
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (askCode) input.current?.focus();
  }, [askCode]);

  const back = (
    <Link to={withNext('/login', params)} className="font-semibold text-brand hover:underline">
      {t('auth.backToLogin')}
    </Link>
  );
  if (!failed && !askCode && !complete.error) return <PageLoading />;
  return (
    <main className="mx-auto grid w-full max-w-md gap-6 px-4 py-10 sm:py-16">
      <div>
        <h1 className="text-3xl font-extrabold tracking-tight">{askCode ? t('twoFactor.title') : t('google.title')}</h1>
        {askCode && <p className="mt-2 text-ink-soft">{t('twoFactor.signIn')}</p>}
      </div>
      {failed && <Alert tone={params.get('error') === 'google_cancelled' ? 'info' : 'error'}>{failed}</Alert>}
      {errorCode(complete.error) !== 'two_factor_required' && <ErrorAlert error={complete.error} />}
      {askCode && (
        <form
          className="grid gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            mutate({ body: { code } });
          }}
        >
          <Field label={t('twoFactor.code')} hint={t('twoFactor.anyCodeHint')}>
            {(p) => <Input {...p} ref={input} autoComplete="one-time-code" autoCapitalize="characters" spellCheck={false} maxLength={40} value={code} onChange={(e) => setCode(e.target.value)} />}
          </Field>
          <Button type="submit" size="lg" busy={complete.isPending}>
            {t('auth.login.submit')}
          </Button>
        </form>
      )}
      {back}
    </main>
  );
}
