import { ChevronLeft, ChevronRight } from 'lucide-react';
import { useMutation } from '@tanstack/react-query';
import { useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { api, uploadPhoto } from '@/api/client';
import { Button } from '@/components/ui/button';
import { ErrorAlert } from '@/components/ui/feedback';
import { refreshPaths } from '@/lib/query';
import type { Profile } from './shared';

const maxPhotos = 12;
const longestSide = 2400;

/** Makes a photo from a phone small enough to upload on a slow connection. Anything the browser cannot read is sent as it is, and the server decides. */
async function prepare(file: File): Promise<Blob> {
  try {
    const picture = await createImageBitmap(file, { imageOrientation: 'from-image' });
    const scale = Math.min(1, longestSide / Math.max(picture.width, picture.height));
    if (scale === 1 && file.size < 1_500_000) return file;
    const canvas = document.createElement('canvas');
    canvas.width = Math.round(picture.width * scale);
    canvas.height = Math.round(picture.height * scale);
    canvas.getContext('2d')?.drawImage(picture, 0, 0, canvas.width, canvas.height);
    return await new Promise<Blob>((resolve) => canvas.toBlob((blob) => resolve(blob ?? file), 'image/jpeg', 0.88));
  } catch {
    return file;
  }
}

export function Photos({ provider }: { provider: Profile }) {
  const { t } = useTranslation();
  const input = useRef<HTMLInputElement>(null);
  const refresh = () => void refreshPaths('/api/providers');
  const add = useMutation({
    mutationFn: async (files: File[]) => {
      for (const file of files) await uploadPhoto(provider.id, await prepare(file));
    },
    onSettled: refresh
  });
  const remove = api.useMutation('delete', '/api/providers/{providerId}/photos/{photoId}', { onSettled: refresh });
  const order = api.useMutation('put', '/api/providers/{providerId}/photos', { onSettled: refresh });
  const { photos } = provider;
  const move = (index: number, by: number) => {
    const ids = photos.map((p) => p.id);
    [ids[index], ids[index + by]] = [ids[index + by], ids[index]];
    order.mutate({ params: { path: { providerId: provider.id } }, body: { ids } });
  };
  const busy = add.isPending || remove.isPending || order.isPending;
  return (
    <div className="grid gap-4">
      <ul className="grid grid-cols-1 min-[30rem]:grid-cols-2 gap-4 sm:grid-cols-3">
        {photos.map((photo, i) => (
          <li key={photo.id} className="border bg-raised">
            <img src={photo.small_url} alt={t('discovery.photo', { n: i + 1, total: photos.length })} className="aspect-[4/3] w-full object-cover" />
            <div className="flex items-center justify-between">
              <Button variant="quiet" size="icon" disabled={busy || i === 0} aria-label={t('provider.photoEarlier', { n: i + 1 })} onClick={() => move(i, -1)}>
                <ChevronLeft aria-hidden />
              </Button>
              {i === 0 && <span className="text-[0.9375rem] font-[600]">{t('provider.cover')}</span>}
              <Button variant="quiet" size="icon" disabled={busy || i === photos.length - 1} aria-label={t('provider.photoLater', { n: i + 1 })} onClick={() => move(i, 1)}>
                <ChevronRight aria-hidden />
              </Button>
              <Button
                variant="dangerQuiet"
                size="sm"
                className="mr-3"
                disabled={busy}
                aria-label={t('provider.photoDelete', { n: i + 1 })}
                onClick={() => remove.mutate({ params: { path: { providerId: provider.id, photoId: photo.id } } })}
              >
                {t('common.delete')}
              </Button>
            </div>
          </li>
        ))}
      </ul>
      <ErrorAlert error={add.error ?? remove.error ?? order.error} />
      <input
        ref={input}
        type="file"
        accept="image/jpeg,image/png,image/webp"
        multiple
        className="sr-only"
        tabIndex={-1}
        aria-label={t('provider.addPhotos')}
        onChange={(e) => {
          const files = [...(e.target.files ?? [])].slice(0, maxPhotos - photos.length);
          e.target.value = '';
          if (files.length) add.mutate(files);
        }}
      />
      <Button variant="secondary" className="justify-self-start" busy={add.isPending} disabled={photos.length >= maxPhotos} onClick={() => input.current?.click()}>
        {t('provider.addPhotos')}
      </Button>
      <p className="text-[0.9375rem] text-soft">{t('provider.photosHint', { max: maxPhotos })}</p>
    </div>
  );
}
