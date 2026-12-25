import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { App } from '@/app/app';
import { initI18n } from '@/lib/i18n';
import { watchInstall } from '@/lib/install';
import { registerOffline } from '@/lib/offline';
import { watchErrors } from '@/lib/report';
import { restoreSession, useSession } from '@/lib/session';
import '@/styles/index.css';

watchErrors();
// The booking widget runs inside other websites. It never holds a session, and
// the website chooses its language.
const embedded = window.location.pathname.startsWith('/embed/');
if (embedded) {
  useSession.setState({ status: 'guest' });
} else {
  void restoreSession();
  registerOffline();
  watchInstall();
}
void initI18n(embedded ? (new URLSearchParams(window.location.search).get('lang') === 'en' ? 'en' : 'id') : undefined).then(() => {
  createRoot(document.getElementById('root')!).render(
    <StrictMode>
      <App />
    </StrictMode>
  );
});
