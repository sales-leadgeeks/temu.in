import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { api } from '@/api/client';
import { DayChart } from '@/components/day-chart';
import { PeriodPicker, usePeriod } from '@/components/period';
import { Stats } from '@/components/stat';
import { Loading, LoadError } from '@/components/ui/feedback';
import { Badge, Card, PageHeader } from '@/components/ui/layout';
import { count, rupiah } from '@/lib/format';
import { usePageMeta } from '@/lib/page';

export function OverviewPage() {
  const { t } = useTranslation();
  usePageMeta({ title: t('admin.nav.overview') });
  const { period } = usePeriod();
  const { data, error, isPending, refetch } = api.useQuery('get', '/api/admin/overview', { params: { query: period } }, { placeholderData: (previous) => previous });
  const o = data?.overview;
  const waiting: [string, string, number][] = o
    ? [
        ['/admin/providers?status=pending', t('admin.waitingProviders'), o.waiting.providers],
        ['/admin/refunds?status=manual_required', t('admin.waitingRefunds'), o.waiting.refunds],
        ['/admin/notifications?status=dead_letter', t('admin.waitingNotifications'), o.waiting.notifications]
      ]
    : [];
  return (
    <>
      <PageHeader title={t('admin.nav.overview')}>{t('admin.overviewHint')}</PageHeader>
      {isPending && <Loading />}
      {error && <LoadError error={error} retry={() => void refetch()} />}
      {o && (
        <div className="grid gap-6">
          <Card>
            <h2 className="mb-3 text-xl font-bold">{t('admin.waiting')}</h2>
            <ul className="grid gap-2">
              {waiting.map(([to, label, n]) => (
                <li key={to} className="flex items-center gap-3">
                  <Badge tone={n ? 'wait' : 'good'}>{count(n)}</Badge>
                  <Link to={to} className="font-semibold text-brand hover:underline">
                    {label}
                  </Link>
                </li>
              ))}
            </ul>
          </Card>
          <div>
            <PeriodPicker />
            <Stats
              items={[
                { label: t('admin.received'), value: rupiah(o.received), hint: t('admin.refundedHint', { amount: rupiah(o.refunded) }) },
                { label: t('admin.newBookings'), value: count(o.bookings), hint: t('admin.closedHint', { completed: count(o.completed), cancelled: count(o.cancelled) }) },
                { label: t('admin.newUsers'), value: count(o.new_users) },
                { label: t('admin.newProviders'), value: count(o.new_providers) }
              ]}
            />
          </div>
          <div className="grid gap-6 xl:grid-cols-2">
            <Card>
              <DayChart title={t('admin.receivedPerDay')} points={o.days.map((d) => ({ date: d.date, value: d.revenue }))} format={rupiah} />
            </Card>
            <Card>
              <DayChart title={t('admin.bookingsPerDay')} points={o.days.map((d) => ({ date: d.date, value: d.bookings }))} format={(n) => t('provider.appointmentCount', { count: n })} />
            </Card>
          </div>
        </div>
      )}
    </>
  );
}
