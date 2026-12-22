/** A problem document the server answered with. */
export class ApiError extends Error {
  constructor(
    public code: string,
    message: string,
  ) {
    super(message)
  }
}

type Result<T> = { data?: T; error?: unknown }

/** Unwraps an openapi-fetch result, turning a problem document into an ApiError. */
export function must<T>({ data, error }: Result<T>): T {
  if (error || data === undefined) {
    const p = (error ?? {}) as { code?: string; detail?: string; title?: string }
    throw new ApiError(p.code ?? 'unknown', p.detail ?? p.title ?? 'Request failed')
  }
  return data
}

/** For operations with no response body (204): throws only when the server answered a problem. */
export function mustOk(res: { error?: unknown }): void {
  if (res.error) must({ error: res.error })
}
