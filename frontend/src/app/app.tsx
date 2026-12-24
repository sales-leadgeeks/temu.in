import { QueryClientProvider } from '@tanstack/react-query';
import { RouterProvider } from 'react-router/dom';
import { createBrowserRouter } from 'react-router';
import { Toaster } from 'sonner';
import { queryClient } from '@/lib/query';
import { useTheme } from '@/lib/theme';
import { routes } from './routes';

const router = createBrowserRouter(routes);

export function App() {
  const theme = useTheme();
  return (
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
      <Toaster theme={theme} position="top-center" toastOptions={{ className: 'font-sans! text-[0.95rem]!' }} />
    </QueryClientProvider>
  );
}
