import { Clock, Pencil, Trash2, UserPlus } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { toast } from 'sonner';
import { z } from 'zod';
import { api } from '@/api/client';
import { Button } from '@/components/ui/button';
import { ConfirmDialog, Dialog } from '@/components/ui/dialog';
import { ErrorAlert, LoadError, Loading } from '@/components/ui/feedback';
import { Checkbox, Field, Input, SwitchRow } from '@/components/ui/form';
import { Badge, Card, PageHeader } from '@/components/ui/layout';
import { requiredText, useFieldError, useZodForm } from '@/lib/forms';
import { usePageMeta } from '@/lib/page';
import { refreshPaths } from '@/lib/query';
import { useProvider } from './shared';
import { type Person, useTeam } from './use-team';

const done = (message: string) => {
  toast.success(message);
  void refreshPaths('/api/providers');
};

function PersonDialog({ person, onClose }: { person: Person | null; onClose: () => void }) {
  const { t } = useTranslation();
  const provider = useProvider();
  const { people } = useTeam();
  const fieldError = useFieldError();
  const path = { providerId: provider.id };
  const services = api.useQuery('get', '/api/providers/{providerId}/services', { params: { path, query: { limit: 100 } } });
  // Customers choose by name, so a second person means the first needs one too.
  const unnamed = person ? undefined : people.find((p) => !p.name);
  const needsName = !person || people.length > 1;
  const form = useZodForm(z.object({ name: needsName ? requiredText(80) : z.string().trim().max(80, 'tooLong'), first: unnamed ? requiredText(80) : z.string() }), { name: person?.name ?? '', first: '' });
  const [skills, setSkills] = useState<Set<string> | null>(person && new Set(person.service_ids));
  const [active, setActive] = useState(person?.is_active ?? true);
  const create = api.useMutation('post', '/api/providers/{providerId}/staff');
  const update = api.useMutation('put', '/api/providers/{providerId}/staff/{staffId}');
  const all = services.data?.services ?? [];
  const chosen = skills ?? new Set(all.map((s) => s.id));
  const save = form.handleSubmit(async ({ name, first }) => {
    const skillsOf = (ids: Iterable<string>) => [...ids].filter((id) => all.some((s) => s.id === id));
    try {
      if (unnamed) {
        const { service_ids, is_active, sort_order } = unnamed;
        await update.mutateAsync({ params: { path: { ...path, staffId: unnamed.id } }, body: { name: first, service_ids: skillsOf(service_ids), is_active, sort_order } });
      }
      if (person) await update.mutateAsync({ params: { path: { ...path, staffId: person.id } }, body: { name, service_ids: skillsOf(chosen), is_active: active, sort_order: person.sort_order } });
      else await create.mutateAsync({ params: { path }, body: { name, service_ids: skillsOf(chosen), sort_order: people.length } });
    } catch {
      return; // shown below
    }
    done(t('common.saved'));
    onClose();
  });
  const { errors } = form.formState;
  return (
    <Dialog open onClose={onClose} title={person ? t('team.edit') : t('team.add')}>
      <form noValidate className="grid gap-5" onSubmit={(e) => void save(e)}>
        {unnamed && (
          <Field label={t('team.firstName')} hint={t('team.firstNameHint')} error={fieldError(errors.first)}>
            {(p) => <Input {...p} {...form.register('first')} />}
          </Field>
        )}
        <Field label={t('team.name')} optional={!needsName} hint={needsName ? undefined : t('team.nameHint')} error={fieldError(errors.name)}>
          {(p) => <Input {...p} {...form.register('name')} />}
        </Field>
        <fieldset className="grid gap-2">
          <legend className="mb-1 font-semibold">{t('team.skills')}</legend>
          {services.isPending && <Loading className="h-8" rows={2} />}
          {services.data && all.length === 0 && <p className="text-ink-soft">{t('team.noServices')}</p>}
          {all.map((s) => (
            <Checkbox
              key={s.id}
              label={s.name}
              checked={chosen.has(s.id)}
              onChange={(e) => {
                const next = new Set(chosen);
                if (e.target.checked) next.add(s.id);
                else next.delete(s.id);
                setSkills(next);
              }}
            />
          ))}
        </fieldset>
        {person && people.length > 1 && <SwitchRow label={t('team.active')} hint={t('team.activeHint')} checked={active} onChange={setActive} />}
        <ErrorAlert error={create.error ?? update.error ?? services.error} />
        <Button type="submit" busy={create.isPending || update.isPending} disabled={!services.data}>
          {t('common.save')}
        </Button>
      </form>
    </Dialog>
  );
}

export function TeamPage() {
  const { t } = useTranslation();
  const provider = useProvider();
  usePageMeta({ title: t('provider.nav.team') });
  const { people, several, nameOf, isPending, error, refetch } = useTeam();
  const [editing, setEditing] = useState<Person | 'new' | null>(null);
  const [leaving, setLeaving] = useState<Person | null>(null);
  const services = api.useQuery('get', '/api/providers/{providerId}/services', { params: { path: { providerId: provider.id }, query: { limit: 100 } } });
  const remove = api.useMutation('delete', '/api/providers/{providerId}/staff/{staffId}', {
    onSuccess: () => {
      done(t('team.removed'));
      setLeaving(null);
    }
  });
  return (
    <>
      <PageHeader
        title={t('provider.nav.team')}
        action={
          <Button onClick={() => setEditing('new')} disabled={isPending}>
            <UserPlus aria-hidden />
            {t('team.add')}
          </Button>
        }
      >
        {t('team.hint')}
      </PageHeader>
      {isPending && <Loading className="h-24" />}
      {error && <LoadError error={error} retry={refetch} />}
      <ul className="grid gap-3">
        {people.map((p) => {
          const names = services.data?.services.filter((s) => p.service_ids.includes(s.id)).map((s) => s.name);
          return (
            <li key={p.id}>
              <Card className="flex flex-wrap items-center gap-x-6 gap-y-3">
                <div className="min-w-0 flex-1 basis-60">
                  <h2 className="flex flex-wrap items-center gap-2 text-lg font-bold">
                    {nameOf(p)}
                    {!p.is_active && <Badge>{t('team.away')}</Badge>}
                  </h2>
                  <p className="text-ink-soft">{names && (names.length ? names.join(', ') : t('team.nothing'))}</p>
                </div>
                <div className="flex flex-wrap gap-2">
                  <Button asChild variant="secondary" size="sm">
                    <Link to={`/dashboard/hours?staff=${p.id}`}>
                      <Clock aria-hidden />
                      {t('team.hours')}
                      <span className="sr-only">{nameOf(p)}</span>
                    </Link>
                  </Button>
                  <Button variant="secondary" size="sm" onClick={() => setEditing(p)}>
                    <Pencil aria-hidden />
                    {t('common.edit')}
                    <span className="sr-only">{nameOf(p)}</span>
                  </Button>
                  {several && (
                    <Button variant="dangerQuiet" size="icon" aria-label={t('team.remove', { name: nameOf(p) })} onClick={() => setLeaving(p)}>
                      <Trash2 aria-hidden />
                    </Button>
                  )}
                </div>
              </Card>
            </li>
          );
        })}
      </ul>
      {editing && <PersonDialog person={editing === 'new' ? null : editing} onClose={() => setEditing(null)} />}
      <ConfirmDialog
        open={leaving !== null}
        onClose={() => {
          remove.reset();
          setLeaving(null);
        }}
        title={t('team.removeTitle', { name: leaving ? nameOf(leaving) : '' })}
        description={t('team.removeBody')}
        confirm={t('common.delete')}
        busy={remove.isPending}
        onConfirm={() => leaving && remove.mutate({ params: { path: { providerId: provider.id, staffId: leaving.id } } })}
      >
        <ErrorAlert error={remove.error} />
      </ConfirmDialog>
    </>
  );
}
