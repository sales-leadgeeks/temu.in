import { useTranslation } from 'react-i18next';
import { Navigate, useNavigate } from 'react-router';
import { api } from '@/api/client';
import { PageLoading } from '@/components/ui/feedback';
import { Card, PageHeader } from '@/components/ui/layout';
import { VerifyNotice } from '@/features/auth/verify-notice';
import { usePageMeta } from '@/lib/page';
import { refreshPaths } from '@/lib/query';
import { reloadAccount, useSession } from '@/lib/session';
import { ProfileForm } from './profile-form';
import { useMyProvider } from './use-my-provider';

export function ApplyPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  usePageMeta({ title: t('provider.applyTitle') });
  const verified = useSession((s) => s.account?.is_verified);
  const { provider, isLoading } = useMyProvider();
  const apply = api.useMutation('post', '/api/providers', {
    onSuccess: async () => {
      await reloadAccount();
      await refreshPaths('/api/providers/me');
      void navigate('/dashboard', { replace: true });
    }
  });
  if (isLoading) return <PageLoading />;
  if (provider) return <Navigate to="/dashboard" replace />;
  return (
    <main className="mx-auto max-w-2xl px-4 py-8">
      <PageHeader title={t('provider.applyTitle')}>{t('provider.applyIntro')}</PageHeader>
      {verified ? (
        <Card>
          <ProfileForm submit={t('provider.applySubmit')} busy={apply.isPending} error={apply.error} onSubmit={(body) => apply.mutate({ body })} />
        </Card>
      ) : (
        <VerifyNotice reason={t('auth.verify.reasonProvider')} />
      )}
    </main>
  );
}
