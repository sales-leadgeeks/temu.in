import { Bell } from 'lucide-react';
import { useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useLocation, useNavigate, useNavigation } from 'react-router';
import { api } from '@/api/client';
import { Menu, MenuChoice, MenuItem, MenuLabel, MenuLine } from '@/components/ui/menu';
import { useMyProvider } from '@/features/provider/use-my-provider';
import { withNext } from '@/features/auth/next';
import { cn } from '@/lib/cn';
import { changeLanguage, currentLanguage, type Language } from '@/lib/i18n';
import { signOut, useSession } from '@/lib/session';
import { setTheme, useTheme, type Theme } from '@/lib/theme';

// What the pages for everybody and the two consoles have in common.

function Logo() {
  return (
    <Link to="/" viewTransition className="shrink-0 text-[1.375rem] leading-none font-extrabold tracking-tight font-stretch-[112%] text-print">
      Temu.in
    </Link>
  );
}

export function SkipLink() {
  const { t } = useTranslation();
  return (
    <a href="#main" className="sr-only z-50 bg-pen px-4 py-3 font-bold text-on-pen focus:not-sr-only focus:fixed focus:top-3 focus:left-3">
      {t('nav.skip')}
    </a>
  );
}

/** Moves the focus to the new page, so keyboard and screen reader users notice the change. */
export function useFocusOnNavigation() {
  const { pathname } = useLocation();
  const previous = useRef(pathname);
  useEffect(() => {
    if (previous.current === pathname) return;
    previous.current = pathname;
    document.getElementById('main')?.focus({ preventScroll: true });
  }, [pathname]);
}

/** The next page is on its way: a pen runs along the line of the letterhead. */
function LoadingLine({ className }: { className?: string }) {
  const { state } = useNavigation();
  return state === 'idle' ? null : <div aria-hidden className={cn('running absolute inset-x-0 -bottom-[3px] h-[3px] text-pen', className)} />;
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
  const signIn = useSignInAddress();
  const register = useSignInAddress('/register');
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
        <button type="button" className="-mr-2 min-h-11 shrink-0 px-2 font-medium hover:text-pen data-[state=open]:text-pen">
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
          {item(signIn, t('nav.signIn'))}
          {item(register, t('nav.register'))}
          {item('/for-business', t('nav.forBusiness'))}
          <MenuLine />
          <Preferences />
        </>
      )}
    </Menu>
  );
}

/** Signing in leads back to where somebody was; a booking half made lives in that address. */
function useSignInAddress(to: '/login' | '/register' = '/login') {
  const { pathname, search } = useLocation();
  if (pathname === '/') return to;
  const auth = /^\/(login|register|forgot-password|reset-password|verify-email)/.test(pathname);
  return auth ? withNext(to, new URLSearchParams(search)) : `${to}?next=${encodeURIComponent(pathname + search)}`;
}

/** The letterhead: the name, a few words, and the double line every form has. On the front page it is a card that floats over the page. */
export function Header({ children, wide, floating }: { children?: React.ReactNode; wide?: boolean; floating?: boolean }) {
  const { t } = useTranslation();
  const status = useSession((s) => s.status);
  const signIn = useSignInAddress();
  return (
    <header className={cn('no-print stays-head sticky z-40', floating ? 'sheet top-3 pt-3' : 'top-0 border-b-3 border-double border-print bg-ground')}>
      <div className={cn('flex h-15 items-center gap-x-5 md:gap-x-7', floating ? 'ls-card rounded-full px-4.5 max-sm:gap-x-3 sm:px-7' : 'sheet', wide && 'max-w-[80rem] [--sheet:80rem]')}>
        <Logo />
        <div className="min-w-0 flex-1">{children}</div>
        {status === 'user' && <NotificationLink />}
        {status === 'guest' && (
          <Link to={signIn} className="inline-flex min-h-11 shrink-0 items-center font-bold text-pen hover:text-pen-hover">
            {t('nav.signIn')}
          </Link>
        )}
        <AccountMenu />
        {floating && <LoadingLine className="inset-x-8 bottom-0" />}
      </div>
      {!floating && <LoadingLine />}
    </header>
  );
}

export const headerLink = ({ isActive }: { isActive: boolean }) => cn('inline-flex min-h-11 items-center font-medium hover:text-pen', isActive && 'text-pen underline decoration-2 underline-offset-[0.45em]');

export function BottomBar({ label, floating, children }: { label: string; floating?: boolean; children: React.ReactNode }) {
  return (
    <nav
      aria-label={label}
      className={cn(
        'no-print stays-foot fixed z-40',
        floating ? 'ls-card inset-x-3 bottom-[max(0.75rem,env(safe-area-inset-bottom))] rounded-[26px] px-1.5 py-1' : 'inset-x-0 bottom-0 border-t-2 border-print bg-ground pb-[env(safe-area-inset-bottom)]'
      )}
    >
      <ul className="grid auto-cols-fr grid-flow-col">{children}</ul>
    </nav>
  );
}

export const tab = 'relative grid min-h-14 w-full content-center justify-items-center gap-0.5 text-[0.8125rem] font-medium text-soft font-stretch-[92%]';
export const tabActive = 'font-bold text-pen before:absolute before:inset-x-3 before:-top-0.5 before:h-1 before:bg-pen';
