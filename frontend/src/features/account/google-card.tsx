import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useSearchParams } from 'react-router';
import { toast } from 'sonner';
import { api, type Schemas } from '@/api/client';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/dialog';
import { Alert, ErrorAlert } from '@/components/ui/feedback';
import { Field, PasswordInput } from '@/components/ui/form';
import { Section } from '@/components/ui/layout';
import { Status } from '@/components/ui/mark';
import { useGoogleError } from '@/features/auth/google';
import { useFeatures } from '@/lib/features';
import { reloadAccount } from '@/lib/session';

/** Linking Google to the account, or taking the link away. */
export function GoogleCard({ account }: { account: Schemas['Account'] }) {
  const { t } = useTranslation();
  const [params] = useSearchParams();
  const failed = useGoogleError(params.get('error'));
  const features = useFeatures();
  const [open, setOpen] = useState<'link' | 'unlink' | null>(null);
  const [password, setPassword] = useState('');
  const link = api.useMutation('post', '/api/auth/google/link', { onSuccess: ({ url }) => window.location.assign(url) });
  const unlink = api.useMutation('delete', '/api/me/google', {
    onSuccess: () => {
      toast.success(t('google.unlinked'));
      void reloadAccount();
      close();
    }
  });
  const close = () => {
    setOpen(null);
    setPassword('');
    link.reset();
    unlink.reset();
  };
  if (!features?.google_sign_in && !account.google_linked) return null;
  return (
    <Section title="Google" action={<Status tone={account.google_linked ? 'good' : 'neutral'}>{account.google_linked ? t('google.linked') : t('google.notLinked')}</Status>}>
      <p className="measure text-soft">{account.google_linked ? t('google.linkedBody') : t('google.linkBody')}</p>
      {failed && !account.google_linked && <Alert tone="error">{failed}</Alert>}
      {account.google_linked ? (
        <Button variant="dangerQuiet" className="justify-self-start" disabled={!account.has_password} onClick={() => setOpen('unlink')}>
          {t('google.unlink')}
        </Button>
      ) : (
        <Button variant="secondary" className="justify-self-start" onClick={() => setOpen('link')}>
          {t('google.link')}
        </Button>
      )}
      {account.google_linked && !account.has_password && <p className="text-[0.9375rem] text-soft">{t('google.needsPassword')}</p>}
      <ConfirmDialog
        open={open !== null}
        onClose={close}
        variant={open === 'link' ? 'primary' : 'danger'}
        title={open === 'link' ? t('google.link') : t('google.unlinkTitle')}
        description={open === 'link' ? t('google.confirmBody') : t('google.unlinkBody')}
        confirm={open === 'link' ? t('google.link') : t('google.unlink')}
        disabled={!password}
        busy={link.isPending || link.isSuccess || unlink.isPending}
        onConfirm={() => (open === 'link' ? link : unlink).mutate({ body: { password } })}
      >
        <Field label={t('account.currentPassword')}>{(p) => <PasswordInput {...p} autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />}</Field>
        <ErrorAlert error={open === 'link' ? link.error : unlink.error} />
      </ConfirmDialog>
    </Section>
  );
}
