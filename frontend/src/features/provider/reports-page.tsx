import { useMutation } from '@tanstack/react-query';
import { Download } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { api, download } from '@/api/client';
import { DayChart } from '@/components/day-chart';
import { PeriodPicker, usePeriod } from '@/components/period';
import { Stats } from '@/components/stat';
import { Button } from '@/components/ui/button';
import { EmptyState, ErrorAlert, Loading, LoadError } from '@/components/ui/feedback';
import { Card, DataTable, PageHeader } from '@/components/ui/layout';
import { count, rupiah } from '@/lib/format';
import { currentLanguage } from '@/lib/i18n';
import { usePageMeta } from '@/lib/page';
import { useProvider } from './shared';

export function ReportsPage() {
  const { t } = useTranslation();
  const provider = useProvider();
  usePageMeta({ title: t('provider.nav.reports') });
  const { period } = usePeriod(provider.timezone);
  const { data, error, isPending, refetch } = api.useQuery('get', '/api/providers/{providerId}/analytics', { params: { path: { providerId: provider.id }, query: period } }, { placeholderData: (previous) => previous });
  const save = useMutation({ mutationFn: () => download(`/api/providers/${provider.id}/export/earnings?${new URLSearchParams({ ...period, locale: currentLanguage() })}`, 'earnings.csv') });
  const a = data?.analytics;
  return (
    <>
      <PageHeader
        title={t('provider.nav.reports')}
        action={
          <Button variant="secondary" busy={save.isPending} onClick={() => save.mutate()}>
            <Download aria-hidden />
            {t('provider.exportEarnings')}
          </Button>
        }
      >
        {t('provider.reportsHint')}
      </PageHeader>
      <PeriodPicker timeZone={provider.timezone} />
      <ErrorAlert error={save.error} className="mb-4" />
      {isPending && <Loading />}
      {error && <LoadError error={error} retry={() => void refetch()} />}
      {a && (
        <div className="grid gap-6">
          <Stats
            items={[
              { label: t('provider.onlineRevenue'), value: rupiah(a.totals.online_revenue), hint: a.totals.fees > 0 ? t('provider.onlineRevenueFees', { amount: rupiah(a.totals.fees) }) : t('provider.onlineRevenueHint') },
              { label: t('provider.manualRevenue'), value: rupiah(a.totals.manual_revenue), hint: t('provider.manualRevenueHint') },
              { label: t('provider.appointments'), value: count(a.totals.bookings), hint: t('provider.appointmentsHint', { completed: count(a.totals.completed), upcoming: count(a.totals.upcoming) }) },
              { label: t('provider.nav.customers'), value: count(a.totals.customers), hint: t('provider.lostHint', { cancelled: count(a.totals.cancelled), noShow: count(a.totals.no_show) }) }
            ]}
          />
          <div className="grid gap-6 xl:grid-cols-2">
            <Card>
              <DayChart title={t('provider.revenuePerDay')} points={a.days.map((d) => ({ date: d.date, value: d.revenue }))} format={rupiah} />
            </Card>
            <Card>
              <DayChart title={t('provider.appointmentsPerDay')} points={a.days.map((d) => ({ date: d.date, value: d.bookings }))} format={(n) => t('provider.appointmentCount', { count: n })} />
            </Card>
          </div>
          <section>
            <h2 className="mb-3 text-xl font-bold">{t('provider.perService')}</h2>
            {a.services.length === 0 ? (
              <EmptyState title={t('provider.noBookings')} />
            ) : (
              <DataTable
                caption={t('provider.perService')}
                rows={a.services}
                rowKey={(s) => s.service_name}
                columns={[
                  { header: t('booking.service'), cell: (s) => <span className="font-semibold">{s.service_name}</span> },
                  { header: t('provider.appointments'), numeric: true, cell: (s) => count(s.bookings) },
                  { header: t('provider.revenue'), numeric: true, cell: (s) => rupiah(s.revenue) }
                ]}
              />
            )}
          </section>
        </div>
      )}
    </>
  );
}
