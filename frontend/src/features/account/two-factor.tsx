import { QRCodeSVG } from 'qrcode.react';
import { useState, type FormEvent, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { api } from '@/api/client';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import { Alert, ErrorAlert, LoadError, Loading } from '@/components/ui/feedback';
import { Field, Input, PasswordInput } from '@/components/ui/form';
import { Badge, Card } from '@/components/ui/layout';
import { downloadText } from '@/lib/download';
import { refreshPaths } from '@/lib/query';
import { reloadAccount } from '@/lib/session';

export function CodeInput({ value, onChange, label, hint }: { value: string; onChange: (code: string) => void; label: string; hint?: string }) {
  return (
    <Field label={label} hint={hint}>
      {(p) => <Input {...p} autoComplete="one-time-code" autoCapitalize="characters" spellCheck={false} maxLength={40} value={value} onChange={(e) => onChange(e.target.value)} />}
    </Field>
  );
}

/** The recovery codes, which can only be seen right after they were made. */
function RecoveryCodes({ codes, onDone }: { codes: string[]; onDone: () => void }) {
  const { t } = useTranslation();
  return (
    <div className="grid gap-4">
      <Alert tone="warning" title={t('twoFactor.codesTitle')}>
        {t('twoFactor.codesBody')}
      </Alert>
      <ul className="grid grid-cols-1 gap-1 rounded-xl bg-sunken p-4 font-mono text-sm min-[26rem]:grid-cols-2">
        {codes.map((code) => (
          <li key={code}>{code}</li>
        ))}
      </ul>
      <div className="flex flex-wrap gap-2">
        <Button variant="secondary" onClick={() => downloadText('temu-in-recovery-codes.txt', `Temu.in\n${codes.join('\n')}\n`)}>
          {t('twoFactor.download')}
        </Button>
        <Button onClick={onDone}>{t('twoFactor.saved')}</Button>
      </div>
    </div>
  );
}

function StepForm({ onSubmit, busy, submit, error, children }: { onSubmit: () => void; busy: boolean; submit: string; error: unknown; children: ReactNode }) {
  return (
    <form
      className="grid gap-4"
      onSubmit={(e: FormEvent) => {
        e.preventDefault();
        onSubmit();
      }}
    >
      {children}
      <ErrorAlert error={error} />
      <Button type="submit" busy={busy}>
        {submit}
      </Button>
    </form>
  );
}

function Password({ value, onChange }: { value: string; onChange: (password: string) => void }) {
  const { t } = useTranslation();
  return <Field label={t('account.currentPassword')}>{(p) => <PasswordInput {...p} required autoComplete="current-password" value={value} onChange={(e) => onChange(e.target.value)} />}</Field>;
}

/** Password, then the QR code and a first code, then the recovery codes. */
function Setup({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation();
  const [password, setPassword] = useState('');
  const [code, setCode] = useState('');
  const begin = api.useMutation('post', '/api/me/two-factor');
  const confirm = api.useMutation('post', '/api/me/two-factor/confirm', {
    onSuccess: () => {
      void refreshPaths('/api/me');
      void reloadAccount();
    }
  });
  let body: ReactNode;
  if (confirm.data) {
    body = <RecoveryCodes codes={confirm.data.recovery_codes} onDone={onClose} />;
  } else if (begin.data) {
    body = (
      <StepForm onSubmit={() => confirm.mutate({ body: { code } })} busy={confirm.isPending} submit={t('twoFactor.enable')} error={confirm.error}>
        <p>{t('twoFactor.scan')}</p>
        <div className="justify-self-center rounded-xl bg-white p-4">
          <QRCodeSVG value={begin.data.uri} size={192} title={t('twoFactor.qr')} />
        </div>
        <p className="text-sm text-ink-soft">
          {t('twoFactor.manual')} <code className="font-mono font-semibold break-all text-ink">{begin.data.secret.replace(/(.{4})(?=.)/g, '$1 ')}</code>
        </p>
        <CodeInput label={t('twoFactor.code')} hint={t('twoFactor.codeHint')} value={code} onChange={setCode} />
      </StepForm>
    );
  } else {
    body = (
      <StepForm onSubmit={() => begin.mutate({ body: { password } })} busy={begin.isPending} submit={t('common.continue')} error={begin.error}>
        <p>{t('twoFactor.setupIntro')}</p>
        <Password value={password} onChange={setPassword} />
      </StepForm>
    );
  }
  return (
    <Dialog open onClose={onClose} title={t('twoFactor.setup')}>
      {body}
    </Dialog>
  );
}

/** Switching it off, or new recovery codes: both need the password and a code. */
function Change({ action, onClose }: { action: 'off' | 'codes'; onClose: () => void }) {
  const { t } = useTranslation();
  const [password, setPassword] = useState('');
  const [code, setCode] = useState('');
  const done = () => {
    void refreshPaths('/api/me');
    void reloadAccount();
  };
  const disable = api.useMutation('delete', '/api/me/two-factor', {
    onSuccess: () => {
      toast.success(t('twoFactor.disabled'));
      done();
      onClose();
    }
  });
  const renew = api.useMutation('post', '/api/me/two-factor/recovery-codes', { onSuccess: done });
  const change = action === 'off' ? disable : renew;
  return (
    <Dialog open onClose={onClose} title={action === 'off' ? t('twoFactor.disable') : t('twoFactor.renew')}>
      {renew.data ? (
        <RecoveryCodes codes={renew.data.recovery_codes} onDone={onClose} />
      ) : (
        <StepForm onSubmit={() => change.mutate({ body: { password, code } })} busy={change.isPending} submit={action === 'off' ? t('twoFactor.disable') : t('twoFactor.renew')} error={change.error}>
          <p>{action === 'off' ? t('twoFactor.disableBody') : t('twoFactor.renewBody')}</p>
          <Password value={password} onChange={setPassword} />
          <CodeInput label={t('twoFactor.code')} hint={t('twoFactor.anyCodeHint')} value={code} onChange={setCode} />
        </StepForm>
      )}
    </Dialog>
  );
}

export function TwoFactorCard() {
  const { t } = useTranslation();
  const { data, error, isPending, refetch } = api.useQuery('get', '/api/me/two-factor');
  const [open, setOpen] = useState<'setup' | 'off' | 'codes' | null>(null);
  const close = () => setOpen(null);
  return (
    <Card className="grid gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-xl font-bold">{t('twoFactor.title')}</h2>
        {data && <Badge tone={data.enabled ? 'good' : 'neutral'}>{data.enabled ? t('twoFactor.on') : t('twoFactor.off')}</Badge>}
      </div>
      <p className="text-ink-soft">{t('twoFactor.intro')}</p>
      {isPending && <Loading rows={1} />}
      {error && <LoadError error={error} retry={() => void refetch()} />}
      {data?.required && <Alert tone="warning">{t('twoFactor.required')}</Alert>}
      {data && !data.enabled && (
        <Button className="justify-self-start" onClick={() => setOpen('setup')}>
          {t('twoFactor.setup')}
        </Button>
      )}
      {data?.enabled && (
        <>
          {data.recovery_codes_left < 4 && <Alert tone="warning">{t('twoFactor.fewCodes', { count: data.recovery_codes_left })}</Alert>}
          <div className="flex flex-wrap gap-2">
            <Button variant="secondary" onClick={() => setOpen('codes')}>
              {t('twoFactor.renew')}
            </Button>
            <Button variant="dangerQuiet" onClick={() => setOpen('off')}>
              {t('twoFactor.disable')}
            </Button>
          </div>
        </>
      )}
      {open === 'setup' && <Setup onClose={close} />}
      {(open === 'off' || open === 'codes') && <Change action={open} onClose={close} />}
    </Card>
  );
}
