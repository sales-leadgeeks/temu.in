import type { ComponentType } from 'react';
import { Navigate, Outlet, useParams, type LoaderFunctionArgs, type RouteObject } from 'react-router';
import { api } from '@/api/client';
import { FirstLoading } from '@/components/ui/feedback';
import { RequireAccount, RequireAdmin } from './guards';
import { PublicLayout } from './layouts';
import { NotFoundPage, RouteError } from './status-pages';
import { features } from '@/lib/features';
import { queryClient } from '@/lib/query';

/** Loads a page only when somebody opens it. */
function page<M>(load: () => Promise<M>, name: keyof M): Pick<RouteObject, 'lazy'> {
  return { lazy: async () => ({ Component: (await load())[name] as ComponentType }) };
}

/** Asks for the business while the code of its page is still on the way. */
function loadProvider({ params }: LoaderFunctionArgs) {
  void queryClient.prefetchQuery(api.queryOptions('get', '/api/providers/{providerId}', { params: { path: { providerId: params.slug ?? '' } } }));
  return null;
}

/**
 * Whether the page has a Google button is asked while its code is on the way,
 * and the page waits for the answer, so that the button does not push the form
 * down later. Not for long: without an answer there is a form and no button.
 */
async function loadFeatures() {
  await Promise.race([queryClient.prefetchQuery(features), new Promise((done) => setTimeout(done, 1000))]);
  return null;
}

function LegacyProvider() {
  const { slug = '' } = useParams();
  return <Navigate to={`/p/${slug}`} replace />;
}

const auth = () => import('@/features/auth/pages');
const booking = () => import('@/features/booking/book-page');
const bookings = () => import('@/features/booking/customer-pages');
const account = () => import('@/features/account/pages');
const legal = () => import('@/features/legal/pages');
const provider = () => import('@/features/provider/pages');
// Customers never see it, so they do not download it.
const frame = () => import('./console-layout');
const admin = () => import('@/features/admin/pages');

export const routes: RouteObject[] = [
  {
    element: <Outlet />,
    errorElement: <RouteError />,
    HydrateFallback: FirstLoading,
    children: [
      { path: 'embed/*', ...page(() => import('@/features/embed/embed-page'), 'EmbedMissing') },
      { path: 'embed/:slug', ...page(() => import('@/features/embed/embed-page'), 'EmbedPage') },
      {
        element: <PublicLayout />,
        children: [
          {
            // A broken page keeps the navigation around it.
            errorElement: <RouteError />,
            children: [
              { index: true, ...page(() => import('@/features/discovery/home-page'), 'HomePage') },
              { path: 'search', ...page(() => import('@/features/discovery/search-page'), 'SearchPage') },
              { path: 'p/:slug', loader: loadProvider, ...page(() => import('@/features/discovery/provider-page'), 'ProviderPage') },
              { path: 'p/:slug/book', loader: loadProvider, ...page(booking, 'BookPage') },
              { path: 'login', loader: loadFeatures, ...page(auth, 'LoginPage') },
              { path: 'login/google', ...page(() => import('@/features/auth/google'), 'GoogleReturnPage') },
              { path: 'register', loader: loadFeatures, ...page(auth, 'RegisterPage') },
              { path: 'forgot-password', ...page(auth, 'ForgotPasswordPage') },
              { path: 'reset-password', ...page(auth, 'ResetPasswordPage') },
              { path: 'verify-email', ...page(auth, 'VerifyEmailPage') },
              { path: 'privacy', ...page(legal, 'PrivacyPage') },
              { path: 'terms', ...page(legal, 'TermsPage') },
              { path: 'refunds', ...page(legal, 'RefundsPage') },
              { path: 'for-business', ...page(() => import('@/features/provider/for-business-page'), 'ForBusinessPage') },
              {
                element: <RequireAccount />,
                children: [
                  { path: 'bookings', ...page(bookings, 'BookingsPage') },
                  { path: 'bookings/:id', ...page(bookings, 'BookingPage') },
                  { path: 'bookings/:id/payment', ...page(bookings, 'PaymentReturnPage') },
                  { path: 'bookings/:id/receipt', ...page(bookings, 'ReceiptPage') },
                  { path: 'favorites', ...page(account, 'FavoritesPage') },
                  { path: 'notifications', ...page(account, 'NotificationsPage') },
                  { path: 'account', ...page(account, 'AccountPage') },
                  { path: 'account/security', ...page(() => import('@/features/account/security-page'), 'SecurityPage') },
                  { path: 'dashboard/apply', ...page(() => import('@/features/provider/apply-page'), 'ApplyPage') }
                ]
              },
              { path: '*', element: <NotFoundPage /> }
            ]
          }
        ]
      },
      {
        path: 'dashboard',
        element: <RequireAccount />,
        children: [
          {
            ...page(frame, 'BusinessLayout'),
            children: [
              {
                errorElement: <RouteError />,
                children: [
                  { index: true, ...page(provider, 'TodayPage') },
                  { path: 'calendar', ...page(() => import('@/features/provider/calendar-page'), 'CalendarPage') },
                  { path: 'bookings', ...page(provider, 'ProviderBookingsPage') },
                  { path: 'bookings/:id', ...page(provider, 'ProviderBookingPage') },
                  { path: 'services', ...page(provider, 'ServicesPage') },
                  { path: 'hours', ...page(provider, 'HoursPage') },
                  { path: 'balance', ...page(() => import('@/features/provider/balance-page'), 'BalancePage') },
                  { path: 'promo-codes', ...page(() => import('@/features/provider/promo-page'), 'ProviderPromoPage') },
                  { path: 'team', ...page(() => import('@/features/provider/team-page'), 'TeamPage') },
                  { path: 'customers', ...page(provider, 'CustomersPage') },
                  { path: 'reviews', ...page(provider, 'ProviderReviewsPage') },
                  { path: 'reports', ...page(() => import('@/features/provider/reports-page'), 'ReportsPage') },
                  { path: 'profile', ...page(provider, 'ProfilePage') }
                ]
              }
            ]
          }
        ]
      },
      {
        path: 'admin',
        element: <RequireAdmin />,
        children: [
          {
            ...page(frame, 'AdminLayout'),
            children: [
              {
                errorElement: <RouteError />,
                children: [
                  { index: true, ...page(() => import('@/features/admin/overview-page'), 'OverviewPage') },
                  { path: 'providers', ...page(admin, 'AdminProvidersPage') },
                  { path: 'providers/:id', ...page(admin, 'AdminProviderPage') },
                  { path: 'users', ...page(admin, 'AdminUsersPage') },
                  { path: 'bookings', ...page(admin, 'AdminBookingsPage') },
                  { path: 'payments', ...page(admin, 'AdminPaymentsPage') },
                  { path: 'refunds', ...page(admin, 'AdminRefundsPage') },
                  { path: 'payouts', ...page(admin, 'AdminPayoutsPage') },
                  { path: 'reviews', ...page(admin, 'AdminReviewsPage') },
                  { path: 'notifications', ...page(admin, 'AdminNotificationsPage') },
                  { path: 'promo-codes', ...page(() => import('@/features/provider/promo-page'), 'AdminPromoPage') },
                  { path: 'categories', ...page(admin, 'AdminCategoriesPage') },
                  { path: 'audit', ...page(admin, 'AdminAuditPage') }
                ]
              }
            ]
          }
        ]
      },
      // Addresses of the previous version.
      { path: 'providers', element: <Navigate to="/search" replace /> },
      { path: 'providers/:slug', Component: LegacyProvider },
      { path: 'my-bookings', element: <Navigate to="/bookings" replace /> }
    ]
  }
];
