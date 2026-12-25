import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { api, type Schemas } from '@/api/client';
import { Button, buttonStyle } from '@/components/ui/button';
import { ErrorAlert, LoadError, Loading } from '@/components/ui/feedback';
import { Field, Input } from '@/components/ui/form';
import { Section } from '@/components/ui/layout';
import { useCopy } from '@/lib/copy';
import { formatInstant } from '@/lib/format';
import { refreshPaths } from '@/lib/query';

type Kind = Schemas['CalendarFeed']['kind'];

/** The address is only known right after it was made. */
function NewAddress({ url }: { url: string }) {
  const { t } = useTranslation();
  const copy = useCopy();
  return (
    <div className="arrives grid gap-4 bg-tint p-4">
      <Field label={t('calendar.address')} hint={t('calendar.addressHint')}>
        {(p) => <Input {...p} readOnly value={url} onFocus={(e) => e.target.select()} />}
      </Field>
      <div className="flex flex-wrap gap-3">
        <Button size="sm" onClick={() => void copy(url, t('calendar.copied'))}>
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
    <section className="grid gap-2 border-b pb-4">
      <h3 className="font-[660]">{t(`calendar.kinds.${kind}`)}</h3>
      {feed && (
        <p className="text-soft">
          {t('calendar.since', { when: formatInstant(feed.created_at) })} {feed.last_used_at ? t('calendar.used', { when: formatInstant(feed.last_used_at) }) : t('calendar.unused')}
        </p>
      )}
      {feed && url && <NewAddress url={url} />}
      <div className="flex flex-wrap items-center gap-x-6 gap-y-2">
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
    <Section title={t('calendar.title')}>
      <p className="measure text-soft">{t('calendar.hint')}</p>
      {isPending && <Loading rows={1} />}
      {error && <LoadError error={error} retry={() => void refetch()} />}
      {data && kinds.map((kind) => <Feed key={kind} kind={kind} feed={data.calendar_feeds.find((f) => f.kind === kind)} />)}
    </Section>
  );
}
