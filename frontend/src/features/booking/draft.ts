/**
 * What a customer typed while booking. It survives signing in and reloading,
 * and disappears with the tab.
 */
export interface Draft {
  name: string;
  phone: string;
  notes: string;
  /** The details were complete, so signing in does not ask for them again. */
  done: boolean;
  /** Sent as Idempotency-Key: repeating the same booking returns the first one. */
  key: string;
  /** What the key was made for. A different booking needs a new key. */
  keyFor: string;
}

const storageKey = (providerId: string) => `temu.draft.${providerId}`;

export function loadDraft(providerId: string): Draft {
  const empty = { name: '', phone: '', notes: '', done: false, key: '', keyFor: '' };
  try {
    return { ...empty, ...(JSON.parse(sessionStorage.getItem(storageKey(providerId)) ?? '{}') as Partial<Draft>) };
  } catch {
    return empty;
  }
}

export function saveDraft(providerId: string, draft: Draft) {
  try {
    sessionStorage.setItem(storageKey(providerId), JSON.stringify(draft));
  } catch {
    // Storage is blocked: the form still works, it just does not survive a reload.
  }
}

export function clearDraft(providerId: string) {
  try {
    sessionStorage.removeItem(storageKey(providerId));
  } catch {
    // Nothing was stored.
  }
}

/** The key for this booking: the same one as long as nothing changed. */
export function keyFor(draft: Draft, booking: string): Draft {
  return draft.keyFor === booking && draft.key ? draft : { ...draft, key: crypto.randomUUID(), keyFor: booking };
}
