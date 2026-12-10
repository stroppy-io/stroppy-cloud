// The text of a publication-check finding in the UI's language. The server
// sends a stable code and structured params (the LSP diagnostic's data),
// never prose to show; its English message is the tool's own detail where
// one exists (a parser's error, a test's output), shown after the text.
import type { Translate } from './manifest'

export interface CheckFinding {
  code: string
  message: string
  params?: Record<string, string>
}

// A diagnostic's code as the editor API types it: a string, a number, or a
// link (value and target).
export type DiagnosticCode = string | number | { value: string | number } | undefined

export interface DiagnosticLike {
  code?: DiagnosticCode
  message: string
  // data is the finding the language server attaches: code, params, message.
  data?: Partial<CheckFinding>
}

// isCheckCode tells whether a diagnostic's code names a publication check.
export function isCheckCode(code: DiagnosticCode): code is string {
  return typeof code === 'string' && code !== ''
}

// detail is a finding's message up to its first line break, trimmed.
function detail(message: string): string {
  return message.split('\n')[0].trim()
}

// cause is what a "not validated: <cause>" message carries after the colon.
function cause(message: string): string {
  const colon = message.indexOf(': ')
  return colon >= 0 ? message.slice(colon + 2).trim() : detail(message)
}

// checkText is the finding in the UI's language by its code and params.
export function checkText(
  t: Translate,
  code: string,
  params: Record<string, string> | undefined,
  message: string
): string {
  const p = params ?? {}
  switch (code) {
    case 'key_invalid':
      return p.kind ? t('packs.checks.key_invalid', p) : t('packs.checks.key_invalid_input', p)
    case 'key_duplicate':
    case 'key_reserved':
    case 'text_missing':
    case 'passed_twice':
    case 'name_key_mismatch':
    case 'no_test':
    case 'locale_key_unused':
    case 'tls_group_without_node':
      return t(`packs.checks.${code}`, p)
    case 'not_in_test':
      return p.param ? t('packs.checks.not_in_test', p) : t('packs.checks.not_in_test_stand', p)
    case 'params_mismatch':
      if ('missing' in p || 'extra' in p) {
        if (p.missing && p.extra) return t('packs.checks.params_mismatch_both', p)
        return p.missing
          ? t('packs.checks.params_mismatch_missing', p)
          : t('packs.checks.params_mismatch_extra', p)
      }
      return t('packs.checks.params_mismatch_placeholders', p)
    case 'field_unknown':
      if (p.scope === 'stand' || p.scope === 'env')
        return t(`packs.checks.field_unknown_${p.scope}`, p)
      return t('packs.checks.field_unknown_inputs', p)
    case 'query_invalid':
      if (p.unchecked) {
        const reason = t(`packs.checks.unchecked.${p.unchecked}`)
        const why = cause(message)
        return why
          ? `${t('packs.checks.query_invalid_unchecked', { reason })} (${why})`
          : t('packs.checks.query_invalid_unchecked', { reason })
      }
      return t('packs.checks.query_invalid', { detail: detail(message) })
    case 'evaluation_failed':
    case 'test_failed':
    case 'locale_invalid':
      return t(`packs.checks.${code}`, { detail: detail(message) })
    default:
      return message || code
  }
}

// localizeDiagnostic rewrites a language server's diagnostic in place; the
// editor's markers and the problems list then read the UI's words.
export function localizeDiagnostic(t: Translate, diagnostic: DiagnosticLike): void {
  if (!isCheckCode(diagnostic.code)) return
  diagnostic.message = checkText(t, diagnostic.code, diagnostic.data?.params, diagnostic.message)
}
