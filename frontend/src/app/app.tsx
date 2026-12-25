import { QueryClientProvider } from '@tanstack/react-query';
import { createBrowserRouter, RouterProvider } from 'react-router';
import { Toaster } from 'sonner';
import { Mark } from '@/components/ui/mark';
import { queryClient } from '@/lib/query';
import { useTheme } from '@/lib/theme';
import { routes } from './routes';

const router = createBrowserRouter(routes);

export function App() {
  const theme = useTheme();
  return (
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
      <Toaster
        theme={theme}
        position="top-center"
        icons={{ success: <Mark kind="tick" className="size-5 text-print" />, error: <Mark kind="cross" className="size-5 text-num" /> }}
        toastOptions={{ className: 'font-sans! text-base! rounded-none! border-[1.5px]! border-print! bg-raised! text-ink! shadow-none!' }}
      />
    </QueryClientProvider>
  );
}
