import { codeText, isApiError, normalizePath, reasonText, validationIssues } from '@api/errors'
import { type AnyFieldApi, revalidateLogic } from '@tanstack/react-form'
import { refusalWord } from './pack-texts'

// TanStack Form collects errors as `unknown[]` (zod issues `{message}` or plain strings from
// `setErrorMap`). Return the first human message for a grafana `Field`.
// Pass `field.state.meta`: client-side errors are shown only once the field was blurred
// ("reward early, punish late"); server errors (`errorMap.onServer`) show immediately.
export interface FieldMetaLike {
  errors?: ReadonlyArray<unknown>
  isTouched?: boolean
  isBlurred?: boolean
  errorMap?: { onServer?: unknown; onSubmit?: unknown }
}

export function firstError(
  input: ReadonlyArray<unknown> | FieldMetaLike | undefined
): string | undefined {
  if (!input) return undefined
  if (Array.isArray(input)) return firstMessage(input)
  const meta = input as FieldMetaLike
  const server =
    firstMessage(toArray(meta.errorMap?.onServer)) ?? firstMessage(toArray(meta.errorMap?.onSubmit))
  if (server) return server
  if (!meta.isBlurred && !meta.isTouched) return undefined
  return firstMessage(meta.errors)
}

function toArray(v: unknown): ReadonlyArray<unknown> {
  if (v === undefined || v === null) return []
  return Array.isArray(v) ? v : [v]
}

function firstMessage(errors: ReadonlyArray<unknown> | undefined): string | undefined {
  for (const e of errors ?? []) {
    if (!e) continue
    if (typeof e === 'string') return e
    if (typeof e === 'object' && 'message' in e) {
      const m = (e as { message?: unknown }).message
      if (typeof m === 'string' && m) return m
    }
  }
  return undefined
}

export interface ServerErrors {
  // What is wrong with the whole form: its sentences, else the failure's reason.
  form?: string
  // Fields by path with what is wrong with each.
  fields: Record<string, string>
  // What is wrong with the whole launch, one sentence each: a rule of the form, a
  // refusal the package declared.
  rules: string[]
}

// Map an `ApiError` onto form fields: `validation.errors[].path` → field, a rule of the
// whole form and the rest → form-level. A rule's word comes from the package's texts, and
// so does the word of a refusal the package declared: one of a single input goes on that
// input, the others are said of the whole launch.
export function serverErrors(
  e: unknown,
  fallback: string,
  texts?: ReadonlyMap<string, string>
): ServerErrors {
  if (!isApiError(e))
    return { form: e instanceof Error ? e.message : fallback, fields: {}, rules: [] }
  const { fields, rules } = validationIssues(e.validation, texts)
  // Never the HTTP title ("Service Unavailable"): the reason, else the kind of failure.
  const reason = reasonText(e) ?? (e.detail ? `${codeText(e)}: ${e.detail}` : codeText(e))

  for (const refusal of e.problem?.refusals ?? []) {
    const text = refusalWord(refusal, texts) ?? reason
    if (refusal.field) {
      const path = normalizePath(refusal.field)
      if (!fields[path]) fields[path] = text
    } else if (!rules.includes(text)) {
      rules.push(text)
    }
  }

  const form = rules.length ? rules.join('. ') : Object.keys(fields).length ? undefined : reason
  return { form, fields, rules }
}

// Whether the form itself shows the failure — a rule's word, a field's fault — so that
// the failure's general text is not said twice beside it.
export function formSays(said: ServerErrors | undefined): boolean {
  if (!said) return false
  return said.rules.length > 0 || Object.keys(said.fields).length > 0
}

// Push an `ApiError` into a TanStack form: `validation.errors[].path` land on the fields,
// the rules of the whole form and the remainder on `errorMap.onServer` (rendered next to
// the submit button). `setErrorMap`'s `onServer` slot is typed by the (absent) server
// validator, hence the cast.
export function applyServerErrors(
  form: { setErrorMap: (m: never) => void },
  e: unknown,
  fallback: string,
  texts?: ReadonlyMap<string, string>
): ServerErrors {
  const s = serverErrors(e, fallback, texts)
  form.setErrorMap({ onServer: { form: s.form, fields: s.fields } } as never)
  return s
}

export function formError(v: unknown): string | undefined {
  return typeof v === 'string' && v ? v : undefined
}

// Go-style duration such as `0s`, `30m`, `2h`, `1h30m`.
export const GO_DURATION = /^(\d+h)?(\d+m)?(\d+s)?$/

export function isGoDuration(v: string): boolean {
  return v !== '' && GO_DURATION.test(v)
}

// Russian letters as the server transliterates them (tenant.Slugify).
const CYRILLIC: Record<string, string> = {
  а: 'a',
  б: 'b',
  в: 'v',
  г: 'g',
  д: 'd',
  е: 'e',
  ё: 'e',
  ж: 'zh',
  з: 'z',
  и: 'i',
  й: 'y',
  к: 'k',
  л: 'l',
  м: 'm',
  н: 'n',
  о: 'o',
  п: 'p',
  р: 'r',
  с: 's',
  т: 't',
  у: 'u',
  ф: 'f',
  х: 'kh',
  ц: 'ts',
  ч: 'ch',
  ш: 'sh',
  щ: 'shch',
  ъ: '',
  ы: 'y',
  ь: '',
  э: 'e',
  ю: 'yu',
  я: 'ya',
}

export function slugify(name: string): string {
  return [...name.toLowerCase()]
    .map((c) => CYRILLIC[c] ?? c)
    .join('')
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^[^a-z]+|-$/g, '')
    .slice(0, 40)
    .replace(/-$/, '')
}

export const SLUG_RE = /^[a-z0-9](?:[a-z0-9-]{1,38}[a-z0-9])?$/

/**
 * Validation timing of every form ("reward early, punish late"): a field is
 * checked when it loses focus until the first submit, on every change after
 * it. A field already showing an error is re-checked as it is typed in, so
 * the error goes away the moment the value is fixed — otherwise it would
 * vanish only on the blur of the submit click, the form would shrink under
 * the pointer and swallow that click.
 */
export const REWARD_EARLY = {
  validationLogic: revalidateLogic({ mode: 'blur', modeAfterSubmission: 'change' }),
  listeners: {
    onChange: ({ fieldApi }: { fieldApi: AnyFieldApi }) => {
      if (fieldApi.state.meta.errors.length) void fieldApi.validate('blur')
    },
  },
  // A refused submit takes the person to the first field that says why.
  // Typed by what it reads: a form type here would take part in inferring
  // every form's values.
  onSubmitInvalid: ({
    formApi,
  }: {
    formApi: { state: { fieldMeta: Record<string, { errors: readonly unknown[] } | undefined> } }
  }) =>
    focusFirstInvalid(
      Object.entries(formApi.state.fieldMeta)
        .filter(([, meta]) => meta?.errors.length)
        .map(([name]) => name)
    ),
}

// Focuses the control of the invalid field that stands first on the page;
// a control carries its field's name as its id (`id={field.name}`).
export function focusFirstInvalid(names: readonly string[], root: Document = document) {
  const controls = names.flatMap((name) => {
    const control = root.getElementById(name)
    return control ? [control] : []
  })
  controls.sort((a, b) =>
    a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING ? -1 : 1
  )
  controls[0]?.focus()
}
