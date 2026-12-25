import { QueryClientProvider } from '@tanstack/react-query';
import { Suspense } from 'react';
import { createBrowserRouter, RouterProvider } from 'react-router';
import { optional } from '@/lib/optional';
import { queryClient } from '@/lib/query';
import { routes } from './routes';

const router = createBrowserRouter(routes);
// There is nothing to say before somebody has done something, so it waits until the page is there.
const Toasts = optional(async () => {
  await new Promise((done) => setTimeout(done, 1500));
  return (await import('./toasts')).Toasts;
});

export function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
      <Suspense>
        <Toasts />
      </Suspense>
    </QueryClientProvider>
  );
}
