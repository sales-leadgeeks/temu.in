import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { api } from '@/api/client';
import { DayChart } from '@/components/day-chart';
import { PeriodPicker, usePeriod } from '@/components/period';
import { Totals } from '@/components/stat';
import { Loading, LoadError } from '@/components/ui/feedback';
import { PageHeader, Section } from '@/components/ui/layout';
import { Mark } from '@/components/ui/mark';
import { cn } from '@/lib/cn';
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
      {isPending && <Loading rows={6} />}
      {error && <LoadError error={error} retry={() => void refetch()} />}
      {o && (
        <div className="arrives grid gap-14">
          <Section title={t('admin.waiting')}>
            <ul className="-mt-4">
              {waiting.map(([to, label, n]) => (
                <li key={to} className="flex items-center gap-4 border-b py-3">
                  <Mark kind={n ? 'empty' : 'tick'} className="size-5 text-print" />
                  <span className={cn('type-figure min-w-8 px-1.5 text-center text-xl leading-7', n > 0 && 'bg-mark')}>{count(n)}</span>
                  <Link to={to} viewTransition className="link">
                    {label}
                  </Link>
                </li>
              ))}
            </ul>
          </Section>
          <div>
            <PeriodPicker />
            <Totals
              items={[
                { label: t('admin.received'), value: rupiah(o.received), hint: t('admin.refundedHint', { amount: rupiah(o.refunded) }) },
                { label: t('admin.newBookings'), value: count(o.bookings), hint: t('admin.closedHint', { completed: count(o.completed), cancelled: count(o.cancelled) }) },
                { label: t('admin.newUsers'), value: count(o.new_users) },
                { label: t('admin.newProviders'), value: count(o.new_providers) }
              ]}
            />
          </div>
          <div className="grid gap-x-12 gap-y-14 xl:grid-cols-2">
            <DayChart title={t('admin.receivedPerDay')} points={o.days.map((d) => ({ date: d.date, value: d.revenue }))} format={rupiah} />
            <DayChart title={t('admin.bookingsPerDay')} points={o.days.map((d) => ({ date: d.date, value: d.bookings }))} format={(n) => t('provider.appointmentCount', { count: n })} />
          </div>
        </div>
      )}
    </>
  );
}
