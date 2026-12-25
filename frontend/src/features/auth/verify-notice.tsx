import { useMutation } from '@tanstack/react-query';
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
    <section className="grid gap-4 border-[1.5px] border-print bg-raised p-5">
      <div>
        <h2 className="type-name">
          <span className="bg-mark px-1.5 -mx-1.5">{t('auth.verify.noticeTitle')}</span>
        </h2>
        <p className="measure mt-1">
          {reason} {t('auth.verify.noticeBody', { email: account.email })}
        </p>
      </div>
      <div className="flex flex-wrap items-center gap-x-6 gap-y-2">
        <Button busy={check.isPending} onClick={() => check.mutate()}>
          {t('auth.verify.done')}
        </Button>
        <Button variant="quiet" busy={resend.isPending} onClick={() => resend.mutate({})}>
          {t('auth.verify.resend')}
        </Button>
      </div>
      <p role="status" className="empty:hidden">
        {resend.isSuccess ? t('auth.verify.sent') : check.isSuccess && t('auth.verify.notYet')}
      </p>
      <ErrorAlert error={resend.error ?? check.error} />
    </section>
  );
}
