/** An answer that is not a success, or no answer at all (status 0). */
export class ApiError extends Error {
  constructor(
    readonly status: number,
    /** Stable code from the server; see the `errors` translations. */
    readonly code: string,
    readonly fields: string[] = []
  ) {
    super(`${status} ${code}`);
    this.name = 'ApiError';
  }
}

export async function toApiError(response: Response): Promise<ApiError> {
  const body = (await response.json().catch(() => null)) as { code?: string; details?: unknown } | null;
  const details = Array.isArray(body?.details) ? (body.details as { field?: string }[]) : [];
  const code = body?.code ?? (response.status >= 500 ? 'internal' : 'unknown');
  return new ApiError(response.status, code, details.map((d) => d.field ?? '').filter(Boolean));
}

export function errorCode(error: unknown): string {
  return error instanceof ApiError ? error.code : 'unknown';
}
