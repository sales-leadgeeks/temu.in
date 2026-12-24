import { zodResolver } from '@hookform/resolvers/zod';
import { useForm, type DefaultValues, type FieldError, type FieldValues, type Path, type UseFormReturn } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { z } from 'zod';
import { ApiError } from '@/api/errors';

// Messages are keys of the `validation` translations.
export const requiredText = (max = 255) => z.string().trim().min(1, 'required').max(max, 'tooLong');
export const optionalText = (max: number) => z.string().trim().max(max, 'tooLong');
export const email = z.string().trim().min(1, 'required').email('email').max(255, 'tooLong');
export const newPassword = z.string().min(1, 'required').min(10, 'passwordShort').max(72, 'tooLong');
const phonePattern = /^\+?[0-9][0-9 .-]{6,17}[0-9]$/;
export const phone = z.string().trim().min(1, 'required').regex(phonePattern, 'phone');
export const optionalPhone = z.string().trim().regex(new RegExp(`^$|${phonePattern.source}`), 'phone');

/** The trimmed text of one field of a plain form. */
export function formText(form: HTMLFormElement, name: string): string {
  const value = new FormData(form).get(name);
  return typeof value === 'string' ? value.trim() : '';
}

export function useZodForm<Out extends FieldValues, In extends FieldValues>(schema: z.ZodType<Out, In>, defaultValues: DefaultValues<In>): UseFormReturn<In, unknown, Out> {
  return useForm<In, unknown, Out>({ resolver: zodResolver(schema), defaultValues });
}

/** Translates a field error into its message. */
export function useFieldError() {
  const { t } = useTranslation();
  return (error?: FieldError | { message?: string }): string | undefined => (error ? t(`validation.${error.message || 'invalid'}` as 'validation.invalid') : undefined);
}

/** Marks the fields the server refused. Returns whether there were any. */
export function applyServerErrors<T extends FieldValues>(error: unknown, form: UseFormReturn<T, unknown, FieldValues>, fields: Partial<Record<string, Path<T>>> = {}): boolean {
  if (!(error instanceof ApiError) || error.fields.length === 0) return false;
  const known = form.getValues();
  let marked = false;
  for (const name of error.fields) {
    const path = fields[name] ?? (name in known ? (name as Path<T>) : undefined);
    if (!path) continue;
    form.setError(path, { message: 'invalid' }, { shouldFocus: !marked });
    marked = true;
  }
  return marked;
}
