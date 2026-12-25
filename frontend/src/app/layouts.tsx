import { Bell, CalendarCheck, Heart, House, Search, UserRound, type LucideIcon } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, NavLink, Outlet, ScrollRestoration, useLocation, useNavigate, useNavigation } from 'react-router';
import { api } from '@/api/client';
import { Dialog } from '@/components/ui/dialog';
import { Menu, MenuChoice, MenuItem, MenuLabel, MenuLine } from '@/components/ui/menu';
import { OfflineCopy } from '@/features/booking/offline-copy';
import { ProviderGate } from '@/features/provider/shared';
import { useMyProvider } from '@/features/provider/use-my-provider';
import { cn } from '@/lib/cn';
import { usePaper } from '@/lib/paper';
import { useFeatures } from '@/lib/features';
import { changeLanguage, currentLanguage, type Language } from '@/lib/i18n';
import { signOut, useSession } from '@/lib/session';
import { setTheme, useTheme, type Theme } from '@/lib/theme';

function Logo() {
  return (
    <Link to="/" viewTransition className="shrink-0 text-[1.375rem] leading-none font-extrabold tracking-tight font-stretch-[112%] text-print">
      Temu.in
    </Link>
  );
}

function SkipLink() {
  const { t } = useTranslation();
  return (
    <a href="#main" className="sr-only z-50 bg-pen px-4 py-3 font-bold text-on-pen focus:not-sr-only focus:fixed focus:top-3 focus:left-3">
      {t('nav.skip')}
    </a>
  );
}

/** Moves the focus to the new page, so keyboard and screen reader users notice the change. */
function useFocusOnNavigation() {
  const { pathname } = useLocation();
  const previous = useRef(pathname);
  useEffect(() => {
    if (previous.current === pathname) return;
    previous.current = pathname;
    document.getElementById('main')?.focus({ preventScroll: true });
  }, [pathname]);
}

/** The next page is on its way: a pen runs along the line of the letterhead. */
function LoadingLine() {
  const { state } = useNavigation();
  return state === 'idle' ? null : <div aria-hidden className="running absolute inset-x-0 -bottom-[3px] h-[3px] text-pen" />;
}

function useUnread() {
  const signedIn = useSession((s) => s.status === 'user');
  const { data } = api.useQuery('get', '/api/notifications', { params: { query: { limit: 1 } } }, { enabled: signedIn, refetchInterval: 60_000 });
  return data?.unread ?? 0;
}

function NotificationLink() {
  const { t } = useTranslation();
  const unread = useUnread();
  const shown = unread > 99 ? '99+' : String(unread);
  return (
    <Link
      to="/notifications"
      viewTransition
      className="relative inline-flex min-h-11 min-w-11 items-center justify-center gap-1.5 font-medium hover:text-pen"
    >
      <span className="sr-only">{unread ? t('nav.notificationsUnread', { count: unread, shown }) : t('nav.notifications')}</span>
      <Bell className="size-5.5 md:hidden" strokeWidth={1.75} aria-hidden />
      <span aria-hidden className="max-md:hidden">
        {t('nav.notifications')}
      </span>
      {unread > 0 && (
        <span aria-hidden className="type-figure grid min-w-5 place-items-center bg-num px-1 text-[0.8125rem] leading-5 text-on-num max-md:absolute max-md:top-0.5 max-md:right-0">
          {shown}
        </span>
      )}
    </Link>
  );
}

function Preferences() {
  const { t } = useTranslation();
  const theme = useTheme();
  return (
    <>
      <MenuLabel>{t('nav.language')}</MenuLabel>
      <MenuChoice
        value={currentLanguage()}
        onChange={(v) => void changeLanguage(v as Language)}
        options={[
          { value: 'id', label: 'Bahasa Indonesia' },
          { value: 'en', label: 'English' }
        ]}
      />
      <MenuLine />
      <MenuLabel>{t('nav.theme')}</MenuLabel>
      <MenuChoice
        value={theme}
        onChange={(v) => setTheme(v as Theme)}
        options={[
          { value: 'system', label: t('nav.themeSystem') },
          { value: 'light', label: t('nav.themeLight') },
          { value: 'dark', label: t('nav.themeDark') }
        ]}
      />
    </>
  );
}

function AccountMenu() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const { status, account } = useSession();
  const { provider } = useMyProvider();
  const item = (to: string, label: string) => (
    <MenuItem asChild>
      <Link to={to} viewTransition>
        {label}
      </Link>
    </MenuItem>
  );
  return (
    <Menu
      label={t('nav.menu')}
      trigger={
        <button type="button" className="-mr-2 min-h-11 px-2 font-medium hover:text-pen data-[state=open]:text-pen">
          {t('nav.menu')}
        </button>
      }
    >
      {status === 'user' && account ? (
        <>
          <MenuLabel>
            <span className="block text-base font-bold font-stretch-[100%] text-ink">{account.name}</span>
            {account.email}
          </MenuLabel>
          {item('/bookings', t('nav.bookings'))}
          {item('/favorites', t('nav.favorites'))}
          {item('/account', t('nav.account'))}
          {provider ? item('/dashboard', provider.business_name) : item('/for-business', t('nav.forBusiness'))}
          {account.role === 'admin' && item('/admin', t('nav.admin'))}
          <MenuLine />
          <Preferences />
          <MenuLine />
          <MenuItem
            danger
            onSelect={() => {
              // First away from a private page, which would ask to sign in again.
              void signOut(() => navigate('/'));
            }}
          >
            {t('nav.signOut')}
          </MenuItem>
        </>
      ) : (
        <>
          {item('/login', t('nav.signIn'))}
          {item('/register', t('nav.register'))}
          {item('/for-business', t('nav.forBusiness'))}
          <MenuLine />
          <Preferences />
        </>
      )}
    </Menu>
  );
}

/** The letterhead: the name, a few words, and the double line every form has. */
function Header({ children, wide }: { children?: React.ReactNode; wide?: boolean }) {
  const { t } = useTranslation();
  const status = useSession((s) => s.status);
  return (
    <header className="no-print stays-head sticky top-0 z-40 border-b-3 border-double border-print bg-ground">
      <div className={cn('sheet flex h-15 items-center gap-x-5 md:gap-x-7', wide && 'max-w-[80rem] [--sheet:80rem]')}>
        <Logo />
        <div className="min-w-0 flex-1">{children}</div>
        {status === 'user' && <NotificationLink />}
        {status === 'guest' && (
          <Link to="/login" className="inline-flex min-h-11 items-center font-bold text-pen hover:text-pen-hover">
            {t('nav.signIn')}
          </Link>
        )}
        <AccountMenu />
      </div>
      <LoadingLine />
    </header>
  );
}

const headerLink = ({ isActive }: { isActive: boolean }) => cn('inline-flex min-h-11 items-center font-medium hover:text-pen', isActive && 'text-pen underline decoration-2 underline-offset-[0.45em]');

function BottomBar({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <nav aria-label={label} className="no-print stays-foot fixed inset-x-0 bottom-0 z-40 border-t-2 border-print bg-ground pb-[env(safe-area-inset-bottom)]">
      <ul className="grid auto-cols-fr grid-flow-col">{children}</ul>
    </nav>
  );
}

const tab = 'relative grid min-h-14 w-full content-center justify-items-center gap-0.5 text-[0.8125rem] font-medium text-soft font-stretch-[92%]';
const tabActive = 'font-bold text-pen before:absolute before:inset-x-3 before:-top-0.5 before:h-1 before:bg-pen';

/** Thumb-reach navigation on phones. */
function CustomerBar() {
  const { t } = useTranslation();
  const tabs: [string, LucideIcon, string][] = [
    ['/', House, t('nav.home')],
    ['/search', Search, t('nav.search')],
    ['/bookings', CalendarCheck, t('nav.bookingsShort')],
    ['/favorites', Heart, t('nav.favorites')],
    ['/account', UserRound, t('nav.accountShort')]
  ];
  return (
    <div className="md:hidden">
      <BottomBar label={t('nav.main')}>
        {tabs.map(([to, Icon, label]) => (
          <li key={to}>
            <NavLink to={to} end={to === '/'} viewTransition className={({ isActive }) => cn(tab, isActive && tabActive)}>
              <Icon className="size-5.5" strokeWidth={1.75} aria-hidden />
              {label}
            </NavLink>
          </li>
        ))}
      </BottomBar>
    </div>
  );
}

function Footer() {
  const { t } = useTranslation();
  const support = useFeatures()?.support_email;
  const links: [string, string][] = [
    ['/for-business', t('nav.forBusiness')],
    ['/terms', t('legal.terms')],
    ['/privacy', t('legal.privacy')],
    ['/refunds', t('legal.refunds')]
  ];
  return (
    <footer className="no-print mt-24 pb-20 md:pb-0">
      <div className="sheet">
        <div className="flex flex-wrap items-baseline justify-between gap-x-12 gap-y-3 border-t-3 border-double border-print py-7">
          <p className="text-soft">{t('nav.footer')}</p>
          <nav aria-label={t('nav.footerLinks')}>
            <ul className="flex flex-wrap gap-x-6 gap-y-1">
              {links.map(([to, label]) => (
                <li key={to}>
                  <Link to={to} className="inline-block py-1.5 hover:text-pen hover:underline">
                    {label}
                  </Link>
                </li>
              ))}
              {support && (
                <li>
                  <a href={`mailto:${support}`} className="inline-block py-1.5 hover:text-pen hover:underline">
                    {t('nav.help')}
                  </a>
                </li>
              )}
            </ul>
          </nav>
        </div>
      </div>
    </footer>
  );
}

export function PublicLayout() {
  const { t } = useTranslation();
  usePaper('white');
  useFocusOnNavigation();
  return (
    <div>
      <SkipLink />
      <Header>
        <nav aria-label={t('nav.main')} className="hidden gap-7 md:flex">
          <NavLink to="/search" viewTransition className={headerLink}>
            {t('nav.search')}
          </NavLink>
          <NavLink to="/bookings" viewTransition className={headerLink}>
            {t('nav.bookings')}
          </NavLink>
        </nav>
      </Header>
      {/* A screen high at least: the footer never stands in the way of content that is still coming. */}
      <div id="main" tabIndex={-1} className="min-h-[calc(100dvh-4rem)] overflow-x-clip outline-none">
        <Outlet />
      </div>
      <Footer />
      <CustomerBar />
      <OfflineCopy />
      <ScrollRestoration />
    </div>
  );
}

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
export function ConsoleLayout({ area }: { area: 'provider' | 'admin' }) {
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
        <main id="main" tabIndex={-1} className="min-w-0 overflow-x-clip pt-7 pb-32 outline-none lg:pt-10 lg:pb-24">
          {area === 'provider' ? <ProviderGate>{(p) => <Outlet context={p} />}</ProviderGate> : <Outlet />}
        </main>
      </div>
      <ConsoleBar area={area} label={label} />
      <ScrollRestoration />
    </div>
  );
}
