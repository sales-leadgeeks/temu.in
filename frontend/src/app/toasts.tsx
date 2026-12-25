import { Toaster } from 'sonner';
import { Mark } from '@/components/ui/mark';
import { useTheme } from '@/lib/theme';

/** Says that something has been done, in the place where nothing else is. */
export function Toasts() {
  return (
    <Toaster
      theme={useTheme()}
      position="top-center"
      icons={{ success: <Mark kind="tick" className="size-5 text-print" />, error: <Mark kind="cross" className="size-5 text-num" /> }}
      toastOptions={{ className: 'font-sans! text-base! rounded-none! border-[1.5px]! border-print! bg-raised! text-ink! shadow-none!' }}
    />
  );
}
