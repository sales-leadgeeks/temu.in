import '@testing-library/jest-dom/vitest';
import { cleanup, configure } from '@testing-library/react';
import { initI18n } from '@/lib/i18n';
import { queryClient } from '@/lib/query';
import { endSession } from '@/lib/session';
import { server } from './server';

// The default budget of one second is shorter than a cold render on a machine
// that also runs the Go tests. Waiting longer never makes a wrong assertion pass.
configure({ asyncUtilTimeout: 5000 });

// Node has an experimental localStorage of its own that hides the one of jsdom.
const dom = (globalThis as typeof globalThis & { jsdom?: { window: Pick<Window, 'localStorage' | 'sessionStorage'> } }).jsdom;
for (const key of ['localStorage', 'sessionStorage'] as const) {
  if (dom && globalThis[key] !== dom.window[key]) Object.defineProperty(globalThis, key, { value: dom.window[key], configurable: true });
}

beforeAll(async () => {
  // A request nobody prepared an answer for is a mistake in the test.
  server.listen({ onUnhandledRequest: 'error' });
  await initI18n('id');
});
afterEach(() => {
  cleanup();
  server.resetHandlers();
  endSession();
  queryClient.clear();
  localStorage.clear();
  sessionStorage.clear();
});
afterAll(() => server.close());
