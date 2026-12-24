import { useTranslation } from 'react-i18next';

/** 90 -> "1 jam 30 menit", 2880 -> "2 hari". */
export function useDuration() {
  const { t } = useTranslation();
  return (minutes: number): string => {
    const days = minutes >= 48 * 60 ? Math.floor(minutes / (24 * 60)) : 0;
    const rest = minutes - days * 24 * 60;
    const hours = Math.floor(rest / 60);
    const parts = [
      days > 0 && t('common.days', { count: days }),
      hours > 0 && t('common.hours', { count: hours }),
      (rest % 60 > 0 || minutes === 0) && t('common.minutes', { count: rest % 60 })
    ];
    return parts.filter(Boolean).join(' ');
  };
}
