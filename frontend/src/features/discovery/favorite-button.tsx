import { Heart } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useLocation, useNavigate } from 'react-router';
import { toast } from 'sonner';
import { api } from '@/api/client';
import { Button } from '@/components/ui/button';
import { useErrorText } from '@/components/ui/feedback';
import { cn } from '@/lib/cn';
import { queryClient, refreshPaths } from '@/lib/query';
import { useSession } from '@/lib/session';

export function FavoriteButton({ providerId }: { providerId: string }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const { pathname } = useLocation();
  const errorText = useErrorText();
  const signedIn = useSession((s) => s.status === 'user');
  const options = api.queryOptions('get', '/api/favorites/{providerId}', { params: { path: { providerId } } });
  const saved = api.useQuery('get', '/api/favorites/{providerId}', { params: { path: { providerId } } }, { enabled: signedIn }).data?.favorite ?? false;
  const callbacks = {
    onSuccess: (data: { favorite: boolean }) => {
      queryClient.setQueryData(options.queryKey, data);
      void refreshPaths('/api/favorites');
    },
    onError: (error: unknown) => void toast.error(errorText(error))
  };
  const add = api.useMutation('put', '/api/favorites/{providerId}', callbacks);
  const remove = api.useMutation('delete', '/api/favorites/{providerId}', callbacks);
  return (
    <Button
      variant="secondary"
      size="lg"
      aria-pressed={saved}
      busy={add.isPending || remove.isPending}
      onClick={() => {
        if (!signedIn) return void navigate(`/login?next=${encodeURIComponent(pathname)}`);
        (saved ? remove : add).mutate({ params: { path: { providerId } } });
      }}
    >
      <Heart aria-hidden strokeWidth={1.75} className={cn('transition-[fill] duration-(--t-state)', saved ? 'fill-pen text-pen' : 'fill-transparent')} />
      {saved ? t('discovery.saved') : t('discovery.save')}
    </Button>
  );
}
