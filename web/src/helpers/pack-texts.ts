import type { Schemas } from '@api/types'

// A package's text with its placeholders filled: `{name}` takes the value of
// the parameter `name`. A parameter without a value leaves nothing — the
// raw placeholder never reaches a page — and the punctuation around it is
// tidied.
export function fillText(
  text: string,
  params: Readonly<Record<string, string | number>> | undefined
): string {
  return text
    .replace(/\{([a-zA-Z0-9_]+)\}/g, (_match: string, name: string) => {
      const value = params?.[name]
      return value === undefined ? '' : String(value)
    })
    .replace(/\s+([,.;:!?])/g, '$1')
    .replace(/\s{2,}/g, ' ')
    .replace(/[\s:;,]+$/, '')
    .trim()
}

type PackFailure = Pick<Schemas['PackRunTimelineFailure'], 'key' | 'platform' | 'params'>
type TranslatePlatform = (
  key: `runs.pack.platformFailure.${Schemas['PackPlatformFailure']}`
) => string

// What a failure says: a platform failure in the SPA's words with the
// places it names (machine, image, service) beside them; a test's own in
// the package's text with its placeholders filled, or its key without one.
export function packFailureText(
  failure: PackFailure,
  texts: Readonly<Record<string, string>> | undefined,
  t: TranslatePlatform
): { title: string; detail?: string } {
  if (failure.platform) {
    const places = Object.entries(failure.params ?? {})
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([name, value]) => `${name}: ${value}`)
    return {
      title: t(`runs.pack.platformFailure.${failure.platform}`),
      detail: places.length ? places.join(' · ') : undefined,
    }
  }
  return { title: fillText(texts?.[`failures.${failure.key}`] ?? failure.key, failure.params) }
}
