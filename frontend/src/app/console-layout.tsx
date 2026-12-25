import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { NavLink, Outlet, ScrollRestoration, useLocation } from 'react-router';
import { Dialog } from '@/components/ui/dialog';
import { ProviderGate } from '@/features/provider/shared';
import { useMyProvider } from '@/features/provider/use-my-provider';
import { cn } from '@/lib/cn';
import { usePaper } from '@/lib/paper';
import { BottomBar, Header, SkipLink, tab, tabActive, useFocusOnNavigation } from './chrome';

type Entry = [path: string, label: string];

/** What is opened all day comes first and has no heading; the rest is grouped by what it is about. */
function useConsoleNav(area: 'provider' | 'admin'): { heading?: string; entries: Entry[] }[] {
  const { t } = useTranslation();
  if (area === 'admin') {
    return [
      { entries: [['/admin', t('admin.nav.overview')]] },
      {
        heading: t('nav.groupPeople'),
        entries: [
          ['/admin/providers', t('admin.nav.providers')],
          ['/admin/users', t('admin.nav.users')],
          ['/admin/reviews', t('admin.nav.reviews')]
        ]
      },
      {
        heading: t('nav.groupMoney'),
        entries: [
          ['/admin/bookings', t('admin.nav.bookings')],
          ['/admin/payments', t('admin.nav.payments')],
          ['/admin/refunds', t('admin.nav.refunds')],
          ['/admin/payouts', t('admin.nav.payouts')],
          ['/admin/promo-codes', t('promo.title')]
        ]
      },
      {
        heading: t('nav.groupSystem'),
        entries: [
          ['/admin/notifications', t('admin.nav.notifications')],
          ['/admin/categories', t('admin.nav.categories')],
          ['/admin/audit', t('admin.nav.audit')]
        ]
      }
    ];
  }
  return [
    {
      entries: [
        ['/dashboard', t('provider.nav.today')],
        ['/dashboard/calendar', t('provider.nav.calendar')],
        ['/dashboard/bookings', t('provider.nav.bookings')]
      ]
    },
    {
      heading: t('nav.groupBusiness'),
      entries: [
        ['/dashboard/services', t('provider.nav.services')],
        ['/dashboard/hours', t('provider.nav.hours')],
        ['/dashboard/team', t('provider.nav.team')],
        ['/dashboard/promo-codes', t('promo.title')],
        ['/dashboard/profile', t('provider.nav.profile')]
      ]
    },
    {
      heading: t('nav.groupResults'),
      entries: [
        ['/dashboard/customers', t('provider.nav.customers')],
        ['/dashboard/reviews', t('provider.nav.reviews')],
        ['/dashboard/reports', t('provider.nav.reports')],
        ['/dashboard/balance', t('balance.title')]
      ]
    }
  ];
}

function ConsoleNav({ area, onChoose }: { area: 'provider' | 'admin'; onChoose?: () => void }) {
  return (
    <div className="grid gap-5">
      {useConsoleNav(area).map(({ heading, entries }, i) => (
        <div key={i}>
          {heading && <p className="type-label pb-0.5">{heading}</p>}
          <ul>
            {entries.map(([to, label]) => (
              <li key={to}>
                <NavLink
                  to={to}
                  end={to === '/admin' || to === '/dashboard'}
                  viewTransition
                  onClick={onChoose}
                  className={({ isActive }) => cn('relative flex min-h-11 items-center font-medium hover:text-pen lg:min-h-9', isActive && 'font-bold text-pen before:absolute before:inset-y-2 before:-left-4 before:w-1 before:bg-pen')}
                >
                  {label}
                </NavLink>
              </li>
            ))}
          </ul>
        </div>
      ))}
    </div>
  );
}

/** Phones and tablets: the pages of every day at the foot, all others behind one word. */
function ConsoleBar({ area, label }: { area: 'provider' | 'admin'; label: string }) {
  const { t } = useTranslation();
  const { pathname } = useLocation();
  const [open, setOpen] = useState(false);
  const [everyDay] = useConsoleNav(area);
  const first: Entry[] =
    area === 'provider'
      ? everyDay.entries
      : [
          ['/admin', t('admin.nav.overview')],
          ['/admin/providers', t('admin.nav.providers')],
          ['/admin/refunds', t('nav.refundsShort')]
        ];
  const elsewhere = !first.some(([to]) => (to === '/admin' || to === '/dashboard' ? pathname === to : pathname.startsWith(to)));
  return (
    <div className="lg:hidden">
      <BottomBar label={label}>
        {first.map(([to, text]) => (
          <li key={to}>
            <NavLink to={to} end={to === '/admin' || to === '/dashboard'} viewTransition className={({ isActive }) => cn(tab, 'type-small', isActive && tabActive)}>
              {text}
            </NavLink>
          </li>
        ))}
        <li>
          <button type="button" aria-haspopup="dialog" onClick={() => setOpen(true)} className={cn(tab, 'type-small', elsewhere && tabActive)}>
            {t('nav.more')}
          </button>
        </li>
      </BottomBar>
      <Dialog open={open} onClose={() => setOpen(false)} title={label}>
        <div className="pl-4">
          <ConsoleNav area={area} onChoose={() => setOpen(false)} />
        </div>
      </Dialog>
    </div>
  );
}

/** Where providers and administrators work: on their own copy of the form. */
function ConsoleLayout({ area }: { area: 'provider' | 'admin' }) {
  const { t } = useTranslation();
  const { provider } = useMyProvider();
  usePaper(area === 'admin' ? 'yellow' : 'pink');
  useFocusOnNavigation();
  const label = area === 'admin' ? t('nav.admin') : t('nav.dashboard');
  return (
    <div className="min-h-dvh">
      <SkipLink />
      <Header wide>
        <span className="block truncate font-medium max-sm:hidden">{area === 'admin' ? label : (provider?.business_name ?? label)}</span>
      </Header>
      <div className="sheet max-w-[80rem] [--sheet:80rem] lg:grid lg:grid-cols-[11.5rem_minmax(0,1fr)] lg:gap-14">
        <nav aria-label={label} className="no-print stays-side sticky top-24 mt-10 self-start pl-4 max-lg:hidden">
          <ConsoleNav area={area} />
        </nav>
        <main id="main" tabIndex={-1} className="-mx-2 min-w-0 overflow-x-clip px-2 pt-7 pb-32 outline-none lg:pt-10 lg:pb-24">
          {area === 'provider' ? <ProviderGate>{(p) => <Outlet context={p} />}</ProviderGate> : <Outlet />}
        </main>
      </div>
      <ConsoleBar area={area} label={label} />
      <ScrollRestoration />
    </div>
  );
}

export function BusinessLayout() {
  return <ConsoleLayout area="provider" />;
}

export function AdminLayout() {
  return <ConsoleLayout area="admin" />;
}
