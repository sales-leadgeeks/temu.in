import { useTranslation } from 'react-i18next';
import type { Schemas } from '@/api/client';
import { Button } from '@/components/ui/button';
import { Field, Textarea } from '@/components/ui/form';
import { Card } from '@/components/ui/layout';
import { useCopy } from '@/lib/copy';

const escape = (text: string) => text.replaceAll('&', '&amp;').replaceAll('"', '&quot;').replaceAll('<', '&lt;');

/** The code a provider pastes into their own website. */
export function WidgetCard({ provider }: { provider: Schemas['ProviderProfile'] }) {
  const { t } = useTranslation();
  const copy = useCopy();
  const address = `${window.location.origin}/embed/${provider.slug}`;
  const code = `<iframe src="${address}" title="${escape(t('embed.title', { name: provider.business_name }))}" style="width:100%;height:760px;border:0" loading="lazy"></iframe>`;
  return (
    <Card className="grid gap-4">
      <div>
        <h2 className="text-xl font-bold">{t('widget.title')}</h2>
        <p className="text-ink-soft">{t('widget.body')}</p>
      </div>
      <Field label={t('widget.code')}>{(p) => <Textarea {...p} readOnly rows={4} className="font-mono text-sm" value={code} onFocus={(e) => e.target.select()} />}</Field>
      <div className="flex flex-wrap gap-2">
        <Button variant="secondary" onClick={() => void copy(code, t('widget.copied'))}>
          {t('widget.copy')}
        </Button>
        <Button asChild variant="quiet">
          <a href={address} target="_blank" rel="noopener">
            {t('widget.preview')}
          </a>
        </Button>
      </div>
    </Card>
  );
}
