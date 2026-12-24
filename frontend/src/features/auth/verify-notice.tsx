import { useMutation } from '@tanstack/react-query';
import { MailCheck } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { api } from '@/api/client';
import { Button } from '@/components/ui/button';
import { ErrorAlert } from '@/components/ui/feedback';
import { reloadAccount, useSession } from '@/lib/session';

/** Asks for the verification email to be opened, and lets it be sent again. */
export function VerifyNotice({ reason }: { reason: string }) {
  const { t } = useTranslation();
  const account = useSession((s) => s.account);
  const resend = api.useMutation('post', '/api/auth/resend-verification');
  const check = useMutation({ mutationFn: reloadAccount });
  if (!account || account.is_verified) return null;
  return (
    <section className="grid gap-3 rounded-2xl bg-sun-soft p-5 text-sun-ink">
      <div className="flex gap-3">
        <MailCheck className="mt-0.5 size-6 shrink-0" aria-hidden />
        <div>
          <h2 className="font-bold">{t('auth.verify.noticeTitle')}</h2>
          <p>
            {reason} {t('auth.verify.noticeBody', { email: account.email })}
          </p>
        </div>
      </div>
      <div className="flex flex-wrap gap-2">
        <Button
          size="sm"
          busy={check.isPending}
          onClick={() => check.mutate()}
        >
          {t('auth.verify.done')}
        </Button>
        <Button size="sm" variant="secondary" busy={resend.isPending} onClick={() => resend.mutate({})}>
          {t('auth.verify.resend')}
        </Button>
      </div>
      <p role="status" className="text-sm empty:hidden">
        {resend.isSuccess ? t('auth.verify.sent') : check.isSuccess && t('auth.verify.notYet')}
      </p>
      <ErrorAlert error={resend.error ?? check.error} />
    </section>
  );
}
