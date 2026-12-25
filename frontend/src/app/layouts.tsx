import {
  Bell,
  CalendarCheck,
  CalendarDays,
  ChartColumn,
  Clock,
  CreditCard,
  FileClock,
  Heart,
  House,
  Landmark,
  LayoutDashboard,
  LogIn,
  LogOut,
  MailWarning,
  Menu as MenuIcon,
  MessageSquareText,
  Search,
  Settings,
  Store,
  Tags,
  Undo2,
  UserRound,
  TicketPercent,
  UserRoundCog,
  UsersRound,
  Wallet,
  Wrench,
  type LucideIcon
} from 'lucide-react';
import { useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, NavLink, Outlet, ScrollRestoration, useLocation, useNavigate, useNavigation } from 'react-router';
import { api } from '@/api/client';
import { Button } from '@/components/ui/button';
import { Menu, MenuChoice, MenuItem, MenuLabel, MenuLine } from '@/components/ui/menu';
import { OfflineCopy } from '@/features/booking/offline-copy';
import { ProviderGate } from '@/features/provider/shared';
import { useMyProvider } from '@/features/provider/use-my-provider';
import { cn } from '@/lib/cn';
import { changeLanguage, currentLanguage, type Language } from '@/lib/i18n';
import { useFeatures } from '@/lib/features';
import { signOut, useSession } from '@/lib/session';
import { setTheme, useTheme, type Theme } from '@/lib/theme';

function Logo() {
  return (
    <Link to="/" className="flex shrink-0 items-center gap-2 text-lg font-extrabold tracking-tight">
      <img src="/favicon.svg" alt="" width="28" height="28" />
      Temu.in
    </Link>
  );
}

function SkipLink() {
  const { t } = useTranslation();
  return (
    <a href="#main" className="sr-only z-50 rounded-lg bg-brand px-4 py-2 font-semibold text-on-brand focus:not-sr-only focus:fixed focus:top-3 focus:left-3">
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

function LoadingBar() {
  const { state } = useNavigation();
  return state === 'idle' ? null : <div aria-hidden className="fixed inset-x-0 top-0 z-50 h-1 animate-pulse bg-brand" />;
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
    <Link to="/notifications" aria-label={unread ? t('nav.notificationsUnread', { count: unread, shown }) : t('nav.notifications')} className="relative grid size-11 place-items-center rounded-lg hover:bg-sunken">
      <Bell className="size-5.5" aria-hidden />
      {unread > 0 && <span aria-hidden className="absolute top-1.5 right-1.5 grid min-w-4.5 place-items-center rounded-full bg-holiday px-1 text-[0.7rem] font-bold text-on-holiday">{shown}</span>}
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
  const item = (to: string, Icon: LucideIcon, label: string) => (
    <MenuItem asChild>
      <Link to={to}>
        <Icon aria-hidden />
        {label}
      </Link>
    </MenuItem>
  );
  return (
    <Menu
      label={t('nav.menu')}
      trigger={
        <button type="button" aria-label={t('nav.menu')} className="grid size-11 place-items-center rounded-lg hover:bg-sunken">
          {account ? <UserRound className="size-5.5" aria-hidden /> : <MenuIcon className="size-5.5" aria-hidden />}
        </button>
      }
    >
      {status === 'user' && account ? (
        <>
          <MenuLabel>
            <span className="block font-semibold text-ink">{account.name}</span>
            {account.email}
          </MenuLabel>
          {item('/bookings', CalendarCheck, t('nav.bookings'))}
          {item('/favorites', Heart, t('nav.favorites'))}
          {item('/account', Settings, t('nav.account'))}
          {provider ? item('/dashboard', Store, provider.business_name) : item('/for-business', Store, t('nav.forBusiness'))}
          {account.role === 'admin' && item('/admin', LayoutDashboard, t('nav.admin'))}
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
            <LogOut aria-hidden />
            {t('nav.signOut')}
          </MenuItem>
        </>
      ) : (
        <>
          {item('/login', LogIn, t('nav.signIn'))}
          {item('/register', UserRound, t('nav.register'))}
          {item('/for-business', Store, t('nav.forBusiness'))}
          <MenuLine />
          <Preferences />
        </>
      )}
    </Menu>
  );
}

function Header({ children, wide }: { children?: React.ReactNode; wide?: boolean }) {
  const { t } = useTranslation();
  const status = useSession((s) => s.status);
  return (
    <header className="no-print sticky top-0 z-40 border-b bg-surface/95 backdrop-blur">
      <div className={cn('mx-auto flex h-16 items-center gap-2 px-4', wide ? 'max-w-[84rem]' : 'max-w-6xl')}>
        <Logo />
        <div className="ml-4 flex-1">{children}</div>
        {status === 'user' && <NotificationLink />}
        {status === 'guest' && (
          <Button asChild size="sm" className="max-sm:hidden">
            <Link to="/login">{t('nav.signIn')}</Link>
          </Button>
        )}
        <AccountMenu />
      </div>
    </header>
  );
}

const headerLink = ({ isActive }: { isActive: boolean }) => cn('rounded-lg px-3 py-2 font-semibold hover:bg-sunken', isActive && 'text-brand');

/** Thumb-reach navigation on phones. */
function BottomNav() {
  const { t } = useTranslation();
  const tabs: [string, LucideIcon, string][] = [
    ['/', House, t('nav.home')],
    ['/search', Search, t('nav.search')],
    ['/bookings', CalendarCheck, t('nav.bookingsShort')],
    ['/favorites', Heart, t('nav.favorites')],
    ['/account', UserRound, t('nav.accountShort')]
  ];
  return (
    <nav aria-label={t('nav.main')} className="no-print fixed inset-x-0 bottom-0 z-40 border-t bg-surface pb-[env(safe-area-inset-bottom)] md:hidden">
      <ul className="grid grid-cols-5">
        {tabs.map(([to, Icon, label]) => (
          <li key={to}>
            <NavLink to={to} end={to === '/'} className={({ isActive }) => cn('grid min-h-15 content-center justify-items-center gap-0.5 text-xs font-medium text-ink-soft', isActive && 'font-bold text-brand')}>
              <Icon className="size-5.5" aria-hidden />
              {label}
            </NavLink>
          </li>
        ))}
      </ul>
    </nav>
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
    <footer className="no-print mt-16 border-t bg-surface pb-20 md:pb-0">
      <div className="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-x-8 gap-y-4 px-4 py-8 text-sm text-ink-soft">
        <p>{t('nav.footer')}</p>
        <nav aria-label={t('nav.footerLinks')}>
          <ul className="flex flex-wrap gap-x-5 gap-y-1">
            {links.map(([to, label]) => (
              <li key={to}>
                <Link to={to} className="inline-block py-1 hover:text-brand hover:underline">
                  {label}
                </Link>
              </li>
            ))}
            {support && (
              <li>
                <a href={`mailto:${support}`} className="inline-block py-1 hover:text-brand hover:underline">
                  {t('nav.help')}
                </a>
              </li>
            )}
          </ul>
        </nav>
      </div>
    </footer>
  );
}

export function PublicLayout() {
  const { t } = useTranslation();
  useFocusOnNavigation();
  return (
    <div className="flex min-h-dvh flex-col">
      <SkipLink />
      <LoadingBar />
      <Header>
        <nav aria-label={t('nav.main')} className="hidden gap-1 md:flex">
          <NavLink to="/search" className={headerLink}>
            {t('nav.search')}
          </NavLink>
          <NavLink to="/bookings" className={headerLink}>
            {t('nav.bookings')}
          </NavLink>
        </nav>
      </Header>
      <div id="main" tabIndex={-1} className="flex-1 outline-none">
        <Outlet />
      </div>
      <Footer />
      <BottomNav />
      <OfflineCopy />
      <ScrollRestoration />
    </div>
  );
}

type NavEntry = [path: string, icon: LucideIcon, label: string];

function useConsoleNav(area: 'provider' | 'admin'): NavEntry[] {
  const { t } = useTranslation();
  if (area === 'admin') {
    return [
      ['/admin', ChartColumn, t('admin.nav.overview')],
      ['/admin/providers', Store, t('admin.nav.providers')],
      ['/admin/users', UsersRound, t('admin.nav.users')],
      ['/admin/bookings', CalendarCheck, t('admin.nav.bookings')],
      ['/admin/payments', CreditCard, t('admin.nav.payments')],
      ['/admin/refunds', Undo2, t('admin.nav.refunds')],
      ['/admin/payouts', Landmark, t('admin.nav.payouts')],
      ['/admin/reviews', MessageSquareText, t('admin.nav.reviews')],
      ['/admin/notifications', MailWarning, t('admin.nav.notifications')],
      ['/admin/promo-codes', TicketPercent, t('promo.title')],
      ['/admin/categories', Tags, t('admin.nav.categories')],
      ['/admin/audit', FileClock, t('admin.nav.audit')]
    ];
  }
  return [
    ['/dashboard', LayoutDashboard, t('provider.nav.today')],
    ['/dashboard/calendar', CalendarDays, t('provider.nav.calendar')],
    ['/dashboard/bookings', CalendarCheck, t('provider.nav.bookings')],
    ['/dashboard/services', Wrench, t('provider.nav.services')],
    ['/dashboard/hours', Clock, t('provider.nav.hours')],
    ['/dashboard/team', UserRoundCog, t('provider.nav.team')],
    ['/dashboard/promo-codes', TicketPercent, t('promo.title')],
    ['/dashboard/customers', UsersRound, t('provider.nav.customers')],
    ['/dashboard/reviews', MessageSquareText, t('provider.nav.reviews')],
    ['/dashboard/reports', ChartColumn, t('provider.nav.reports')],
    ['/dashboard/balance', Wallet, t('balance.title')],
    ['/dashboard/profile', Store, t('provider.nav.profile')]
  ];
}

/** The working area of providers and administrators: sections on the left, or in a scrolling row on phones. */
export function ConsoleLayout({ area }: { area: 'provider' | 'admin' }) {
  const { t } = useTranslation();
  const entries = useConsoleNav(area);
  const { pathname } = useLocation();
  const list = useRef<HTMLUListElement>(null);
  useFocusOnNavigation();
  useEffect(() => {
    list.current?.querySelector('[aria-current="page"]')?.scrollIntoView?.({ inline: 'center', block: 'nearest' });
  }, [pathname]);
  return (
    <div className="min-h-dvh">
      <SkipLink />
      <LoadingBar />
      <Header wide>
        <span className="text-sm font-semibold text-ink-soft max-sm:hidden">{area === 'admin' ? t('nav.admin') : t('nav.dashboard')}</span>
      </Header>
      <div className="mx-auto max-w-[84rem] lg:grid lg:grid-cols-[13.5rem_minmax(0,1fr)] lg:gap-8 lg:px-4">
        <nav aria-label={area === 'admin' ? t('nav.admin') : t('nav.dashboard')} className="no-print sticky top-16 z-30 self-start border-b bg-ground lg:top-24 lg:mt-8 lg:border-0">
          <ul ref={list} className="flex gap-1 relative overflow-x-auto px-4 py-2 lg:grid lg:px-0">
            {entries.map(([to, Icon, label]) => (
              <li key={to}>
                <NavLink
                  to={to}
                  end={to === '/admin' || to === '/dashboard'}
                  className={({ isActive }) =>
                    cn('flex min-h-11 items-center gap-2.5 rounded-lg px-3 font-medium whitespace-nowrap text-ink-soft hover:bg-sunken hover:text-ink', isActive && 'bg-brand-soft font-bold text-ink')
                  }
                >
                  <Icon className="size-5 shrink-0" aria-hidden />
                  {label}
                </NavLink>
              </li>
            ))}
          </ul>
        </nav>
        <main id="main" tabIndex={-1} className="min-w-0 px-4 py-6 outline-none lg:px-0 lg:py-8">
          {area === 'provider' ? <ProviderGate>{(provider) => <Outlet context={provider} />}</ProviderGate> : <Outlet />}
        </main>
      </div>
      <ScrollRestoration />
    </div>
  );
}
