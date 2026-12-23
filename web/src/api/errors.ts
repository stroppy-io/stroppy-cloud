import { i18n } from '@lib/i18n'
import type { Problem, ValidationResult } from './types'

// The request got no answer: the server is unreachable or the network is down.
export class NetworkError extends Error {
  constructor(cause: unknown) {
    super('network', { cause })
    this.name = 'NetworkError'
  }
}

// RFC 9457 problem+json as thrown by every API call that fails.
export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly title: string
  readonly detail?: string
  readonly validation?: ValidationResult
  readonly problem?: Problem
  /** Stable key of why it failed (`tenant_slug_taken`); its text is ours, see `errorText`. */
  readonly reason?: Problem['reason']
  readonly params: Record<string, string>

  constructor(problem: Partial<Problem> & { status: number }) {
    super(problem.detail ?? problem.title ?? `HTTP ${problem.status}`)
    this.name = 'ApiError'
    this.status = problem.status
    this.code = problem.code ?? `http_${problem.status}`
    this.title = problem.title ?? `HTTP ${problem.status}`
    this.detail = problem.detail
    this.validation = problem.validation
    this.problem = problem as Problem
    this.reason = problem.reason
    this.params = (problem.params ?? {}) as Record<string, string>
  }
}

/**
 * The ApiError of a failed response. `parsed` is the body openapi-fetch has
 * already read (the response stream is consumed by then); a raw fetch passes
 * nothing and the body is read here.
 */
export async function toApiError(res: Response, parsed?: unknown): Promise<ApiError> {
  let body: unknown = parsed
  if (body === undefined) {
    try {
      body = await res.clone().json()
    } catch {
      body = undefined
    }
  }
  if (body && typeof body === 'object' && 'status' in body) {
    return new ApiError(body as Problem)
  }
  return new ApiError({
    status: res.status,
    title: res.statusText || `HTTP ${res.status}`,
    code: `http_${res.status}`,
  })
}

export function isApiError(e: unknown): e is ApiError {
  return e instanceof ApiError
}

/**
 * The UI text of a failure's reason (`common.errors.reasons.<reason>`, values from
 * `params`), or undefined when the reason is absent or has no text yet — callers then
 * fall back to the server's English `detail`.
 */
export function reasonText(e: ApiError): string | undefined {
  if (!e.reason) return undefined
  const key = `common.errors.reasons.${e.reason}`
  return i18n.exists(key) ? i18n.t(key, e.params) : undefined
}

const CODES = new Set([
  'unauthenticated',
  'forbidden',
  'not_found',
  'conflict',
  'invalid',
  'validation_failed',
  'limit_exceeded',
  'unavailable',
  'internal',
])

function statusCode(status: number): string {
  if (status === 401) return 'unauthenticated'
  if (status === 403) return 'forbidden'
  if (status === 404) return 'not_found'
  if (status === 409) return 'conflict'
  if (status === 422 || status === 400) return 'invalid'
  if (status === 429) return 'limit_exceeded'
  if (status === 502 || status === 503 || status === 504) return 'unavailable'
  return 'internal'
}

/** What KIND of failure it is, in the UI language (by the stable `code`, else the status). */
export function codeText(e: ApiError): string {
  const code = CODES.has(e.code) ? e.code : statusCode(e.status)
  return i18n.t(`common.errors.codes.${code}`)
}

/** The best one-line UI text of a failure: its reason, else its kind. */
export function errorText(e: ApiError): string {
  return reasonText(e) ?? codeText(e)
}

type FieldIssue = NonNullable<ValidationResult['errors']>[number]

/** Checks whose bound is a number; the rest (const, prefix, suffix) carry a string. */
const numericChecks =
  /^(gte|gt|lte|lt|min_len|max_len|len|min_items|max_items|min_entries|max_entries|min_properties|max_properties|multiple_of)_/

/**
 * The bound of a check. schemapb puts the rule name in `constraint` ("min_len") and the
 * bound in its English message ("length must be at least 1", "must have at least 3
 * items"): a numeric check takes the last number there, the others the last word.
 */
function constraintValue(code: string, v: FieldIssue): string {
  const c = v.constraint ?? ''
  if (c && !/^[a-z_]+$/.test(c)) return c
  const message = v.message?.trim() ?? ''
  const numbers = numericChecks.test(code) ? message.match(/-?\d+(?:\.\d+)?/g) : null
  if (numbers) return numbers[numbers.length - 1]
  const last = message.split(/\s+/).pop() ?? ''
  return last.replace(/^["'`]|["'`]$/g, '') || c
}

/**
 * One validation issue as UI text: schemapb checks (`ERROR_CODE_GTE_VIOLATED`) by their
 * code with the constraint; domain checks (fit, resources) carry numbers in their own
 * message, which is shown as is.
 */
export function issueText(v: FieldIssue): string {
  const code = v.code.replace(/^ERROR_CODE_/, '').toLowerCase()
  const bound = constraintValue(code, v)
  // "at least 1 character" is an empty required field and reads as one.
  const key = `common.errors.checks.${code === 'min_len_violated' && bound === '1' ? 'required_missing' : code}`
  if (v.code.startsWith('ERROR_CODE_') && i18n.exists(key)) {
    return i18n.t(key, { constraint: bound })
  }
  return v.message ?? `${v.code}${v.constraint ? ` (${v.constraint})` : ''}`
}

// The word of a rule the package wrote for its form, when the release has
// one in the reader's language; undefined for anything but a rule.
function ruleWord(e: FieldIssue, texts?: ReadonlyMap<string, string>): string | undefined {
  if (e.code !== 'ERROR_CODE_RULE_VIOLATED' || !e.rule_id) return undefined
  return texts?.get(`rules.${e.rule_id}`)
}

// A rule of the whole form, not of a field: schemapb reports a rule under
// the path it was declared for, and a rule of the form is declared for its
// own id — no field carries that path.
function isFormRule(e: FieldIssue): boolean {
  return e.code === 'ERROR_CODE_RULE_VIOLATED' && !!e.rule_id && e.path === e.rule_id
}

export interface ValidationIssues {
  // Fields by normalized path with what is wrong with each.
  fields: Record<string, string>
  // What is wrong with the whole launch, one sentence per rule.
  rules: string[]
}

/**
 * Split validation errors into what belongs to a field and what belongs to the
 * whole form. A rule's word comes from the package's texts (`rules.<id>`) when given;
 * without one the generic text of a check stands.
 */
export function validationIssues(
  v?: ValidationResult | null,
  texts?: ReadonlyMap<string, string>
): ValidationIssues {
  const issues: ValidationIssues = { fields: {}, rules: [] }
  for (const e of v?.errors ?? []) {
    if (e.severity === 'WARNING') continue
    const text = ruleWord(e, texts) ?? issueText(e)
    if (isFormRule(e)) {
      if (!issues.rules.includes(text)) issues.rules.push(text)
      continue
    }
    const path = normalizePath(e.path)
    if (!issues.fields[path]) issues.fields[path] = text
  }
  return issues
}

// Map validation errors to a flat `{ 'a.b[0].c': message }` map for forms.
// Server paths are dotted (`params.replicas`); slashes and bracket indexes are normalised.
export function fieldErrorsFrom(v?: ValidationResult | null): Record<string, string> {
  return validationIssues(v).fields
}

export function normalizePath(p: string): string {
  return p
    .replace(/^\/+/, '')
    .replace(/\//g, '.')
    .replace(/\.(\d+)(?=\.|$)/g, '[$1]')
}
