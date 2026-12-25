import { useEffect } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useRouteError } from 'react-router';
import { Button } from '@/components/ui/button';
import { usePageMeta } from '@/lib/page';
import { report } from '@/lib/report';

function StatusPage({ code, title, children, action }: { code: string; title: string; children: string; action: React.ReactNode }) {
  usePageMeta({ title });
  return (
    <main className="mx-auto grid min-h-[60vh] max-w-lg content-center justify-items-start gap-4 px-4 py-16">
      <p aria-hidden className="font-numeral text-7xl leading-none text-holiday">
        {code}
      </p>
      <h1 className="text-3xl font-extrabold tracking-tight">{title}</h1>
      <p className="text-ink-soft">{children}</p>
      <div className="flex flex-wrap gap-2">{action}</div>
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
          <Button asChild variant="secondary">
            <Link to="/">{t('status.home')}</Link>
          </Button>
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
      code="Oops"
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
          <Button asChild variant="secondary">
            <a href="/">{t('status.home')}</a>
          </Button>
        </>
      }
    >
      {outdated ? t('status.outdatedBody') : t('status.errorBody')}
    </StatusPage>
  );
}
