import { CalendarCheck, Heart, House, Search, UserRound, type LucideIcon } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link, NavLink, Outlet, ScrollRestoration } from 'react-router';
import { OfflineCopy } from '@/features/booking/offline-copy';
import { cn } from '@/lib/cn';
import { useFeatures } from '@/lib/features';
import { usePaper } from '@/lib/paper';
import { BottomBar, Header, headerLink, SkipLink, tab, tabActive, useFocusOnNavigation } from './chrome';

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
