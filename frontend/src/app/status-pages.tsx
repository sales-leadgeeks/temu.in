import { useEffect } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useRouteError } from 'react-router';
import { Button } from '@/components/ui/button';
import { usePageMeta } from '@/lib/page';
import { report } from '@/lib/report';

function StatusPage({ code, title, children, action }: { code?: string; title: string; children: string; action: React.ReactNode }) {
  usePageMeta({ title });
  return (
    <main className="sheet grid min-h-[60vh] content-center justify-items-start gap-4 py-16">
      {code && (
        <p aria-hidden className="type-number text-7xl leading-none sm:text-8xl">
          {code}
        </p>
      )}
      <h1 className="type-title">{title}</h1>
      <p className="measure text-lg text-soft">{children}</p>
      <div className="mt-2 flex flex-wrap items-center gap-x-6 gap-y-3">{action}</div>
    </main>
  );
}

export function NotFoundPage() {
  const { t } = useTranslation();
  return (
    <StatusPage
      code="404"
      title={t('status.notFoundTitle')}
      action={
        <>
          <Button asChild>
            <Link to="/search">{t('status.findProvider')}</Link>
          </Button>
          <Link to="/" className="link py-2">
            {t('status.home')}
          </Link>
        </>
      }
    >
      {t('status.notFoundBody')}
    </StatusPage>
  );
}

/** After a deployment the old page asks for files that are gone. One reload gets the new version. */
function isOutdated(error: unknown) {
  return error instanceof TypeError && /dynamically imported module|importing a module|module script/i.test(error.message);
}

const reloadKey = 'temu.reloaded';

export function RouteError() {
  const { t } = useTranslation();
  const error = useRouteError();
  const outdated = isOutdated(error);
  useEffect(() => {
    if (outdated && !sessionStorage.getItem(reloadKey)) {
      sessionStorage.setItem(reloadKey, '1');
      window.location.reload();
      return;
    }
    console.error(error);
    report(error);
  }, [error, outdated]);
  return (
    <StatusPage
      title={outdated ? t('status.outdatedTitle') : t('status.errorTitle')}
      action={
        <>
          <Button
            onClick={() => {
              sessionStorage.removeItem(reloadKey);
              window.location.reload();
            }}
          >
            {t('status.reload')}
          </Button>
          <a href="/" className="link py-2">
            {t('status.home')}
          </a>
        </>
      }
    >
      {outdated ? t('status.outdatedBody') : t('status.errorBody')}
    </StatusPage>
  );
}
