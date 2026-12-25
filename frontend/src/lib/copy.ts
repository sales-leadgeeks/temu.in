import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';

/** Copies text and says whether it worked. */
export function useCopy() {
  const { t } = useTranslation();
  return async (text: string, done: string) => {
    try {
      await navigator.clipboard.writeText(text);
      toast.success(done);
    } catch {
      toast.error(t('common.copyFailed'));
    }
  };
}
