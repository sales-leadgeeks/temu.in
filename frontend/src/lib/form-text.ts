// Apart from forms.ts, so that a page with one search field does not load the
// validation library.

/** The trimmed text of one field of a plain form. */
export function formText(form: HTMLFormElement, name: string): string {
  const value = new FormData(form).get(name);
  return typeof value === 'string' ? value.trim() : '';
}
