import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Navigate, useOutletContext } from 'react-router';
import type { Schemas } from '@/api/client';
import { Alert, LoadError, PageLoading } from '@/components/ui/feedback';
import { useMyProvider } from './use-my-provider';

export type Profile = Schemas['ProviderProfile'];

/** Loads the business once for every page of the dashboard and explains why it may not be public. */
export function ProviderGate({ children }: { children: (provider: Profile) => ReactNode }) {
  const { provider, isLoading, error, refetch } = useMyProvider();
  if (isLoading) return <PageLoading />;
  if (error) return <LoadError error={error} retry={refetch} />;
  if (!provider) return <Navigate to="/dashboard/apply" replace />;
  return (
    <>
      <StatusNotice provider={provider} />
      {children(provider)}
    </>
  );
}

function StatusNotice({ provider }: { provider: Profile }) {
  const { t } = useTranslation();
  if (provider.status === 'pending') {
    return (
      <Alert className="mb-6" title={t('provider.pendingTitle')}>
        {t('provider.pendingBody')}
      </Alert>
    );
  }
  if (provider.status === 'rejected' || provider.status === 'suspended') {
    return (
      <Alert tone="error" className="mb-6" title={provider.status === 'rejected' ? t('provider.rejectedTitle') : t('provider.suspendedTitle')}>
        <p>{provider.status_reason}</p>
        <p className="mt-1">{provider.status === 'rejected' ? t('provider.rejectedBody') : t('provider.suspendedBody')}</p>
      </Alert>
    );
  }
  if (!provider.is_active) {
    return (
      <Alert tone="warning" className="mb-6" title={t('provider.closedTitle')}>
        {t('provider.closedBody')}
      </Alert>
    );
  }
  return null;
}

export function useProvider(): Profile {
  return useOutletContext<Profile>();
}
