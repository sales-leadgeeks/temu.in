import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { api, type Schemas } from '@/api/client';
import { Button, buttonStyle } from '@/components/ui/button';
import { ErrorAlert, LoadError, Loading } from '@/components/ui/feedback';
import { Field, Input } from '@/components/ui/form';
import { Card } from '@/components/ui/layout';
import { formatInstant } from '@/lib/format';
import { refreshPaths } from '@/lib/query';

type Kind = Schemas['CalendarFeed']['kind'];

/** The address is only known right after it was made. */
function NewAddress({ url }: { url: string }) {
  const { t } = useTranslation();
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(url);
      toast.success(t('calendar.copied'));
    } catch {
      toast.error(t('calendar.copyFailed'));
    }
  };
  return (
    <div className="grid gap-3 rounded-xl bg-brand-soft p-4">
      <Field label={t('calendar.address')} hint={t('calendar.addressHint')}>
        {(p) => <Input {...p} readOnly value={url} onFocus={(e) => e.target.select()} />}
      </Field>
      <div className="flex flex-wrap gap-2">
        <Button size="sm" onClick={() => void copy()}>
          {t('calendar.copy')}
        </Button>
        <a className={buttonStyle({ variant: 'secondary', size: 'sm' })} href={url.replace(/^https?:/, 'webcal:')}>
          {t('calendar.open')}
        </a>
      </div>
    </div>
  );
}

function Feed({ kind, feed }: { kind: Kind; feed?: Schemas['CalendarFeed'] }) {
  const { t } = useTranslation();
  const [url, setUrl] = useState<string>();
  const refresh = () => void refreshPaths('/api/me/calendar-feeds');
  const create = api.useMutation('post', '/api/me/calendar-feeds/{kind}', {
    onSuccess: (data) => {
      setUrl(data.url);
      refresh();
    }
  });
  const revoke = api.useMutation('delete', '/api/me/calendar-feeds/{kind}', {
    onSuccess: () => {
      setUrl(undefined);
      toast.success(t('calendar.revoked'));
      refresh();
    }
  });
  const params = { path: { kind } };
  return (
    <section className="grid gap-3 border-t pt-4">
      <h3 className="font-bold">{t(`calendar.kinds.${kind}`)}</h3>
      {feed && (
        <p className="text-sm text-ink-soft">
          {t('calendar.since', { when: formatInstant(feed.created_at) })} {feed.last_used_at ? t('calendar.used', { when: formatInstant(feed.last_used_at) }) : t('calendar.unused')}
        </p>
      )}
      {feed && url && <NewAddress url={url} />}
      <div className="flex flex-wrap gap-2">
        <Button variant="secondary" size="sm" busy={create.isPending} onClick={() => create.mutate({ params })}>
          {feed ? t('calendar.replace') : t('calendar.create')}
        </Button>
        {feed && (
          <Button variant="dangerQuiet" size="sm" busy={revoke.isPending} onClick={() => revoke.mutate({ params })}>
            {t('calendar.revoke')}
          </Button>
        )}
      </div>
      <ErrorAlert error={create.error ?? revoke.error} />
    </section>
  );
}

/** Addresses for the calendar app somebody uses anyway. */
export function CalendarCard({ account }: { account: Schemas['Account'] }) {
  const { t } = useTranslation();
  const { data, error, isPending, refetch } = api.useQuery('get', '/api/me/calendar-feeds');
  const kinds: Kind[] = account.has_provider ? ['customer', 'business'] : ['customer'];
  return (
    <Card className="grid gap-4">
      <div>
        <h2 className="text-xl font-bold">{t('calendar.title')}</h2>
        <p className="text-ink-soft">{t('calendar.hint')}</p>
      </div>
      {isPending && <Loading rows={1} />}
      {error && <LoadError error={error} retry={() => void refetch()} />}
      {data && kinds.map((kind) => <Feed key={kind} kind={kind} feed={data.calendar_feeds.find((f) => f.kind === kind)} />)}
    </Card>
  );
}
