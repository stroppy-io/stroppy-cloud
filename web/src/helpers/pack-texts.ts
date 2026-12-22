import type { Schemas } from '@api/types'
import { i18n } from '@lib/i18n'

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

type DeclaredRefusal = NonNullable<Schemas['Problem']['refusals']>[number]

/** The word of one declared refusal, its placeholders filled with the refusal's parameters: the
 * platform's own in the console's words, a package's in its texts. Undefined when the package
 * has no word for it. */
export function refusalWord(
  refusal: DeclaredRefusal,
  texts?: ReadonlyMap<string, string>
): string | undefined {
  if (refusal.platform) {
    const key = `common.errors.refusals.${refusal.platform}`

    return i18n.exists(key) ? i18n.t(key, refusal.params ?? {}) : undefined
  }

  const template = texts?.get(`refusals.${refusal.key}`)

  return template === undefined ? undefined : fillText(template, refusal.params)
}

/** The words of a problem's declared refusals, in order; a refusal the package has no word
 * for is left out. */
export function refusalWords(
  refusals: Schemas['Problem']['refusals'],
  texts?: ReadonlyMap<string, string>
): string[] {
  return (refusals ?? []).flatMap((refusal) => {
    const word = refusalWord(refusal, texts)
    return word === undefined ? [] : [word]
  })
}

type PackFailure = Pick<Schemas['PackRunTimelineFailure'], 'key' | 'platform' | 'params'>
type TranslatePlatform = (
  key: `runs.pack.platformFailure.${Schemas['PackPlatformFailure']}`
) => string

// What a platform failure carries beside the places it names: what the
// machine printed, and a digest nobody reads.
const OUTPUT = 'tail'
const NOT_PLACES = new Set([OUTPUT, 'sha256'])

// What a failure says: a platform failure in the SPA's words with the
// places it names (machine, image, service) beside them and what the machine
// printed apart, which is a log and never a part of a sentence; a test's own
// in the package's text with its placeholders filled, or its key without one.
export function packFailureText(
  failure: PackFailure,
  texts: Readonly<Record<string, string>> | undefined,
  t: TranslatePlatform
): { title: string; detail?: string; output?: string } {
  if (failure.platform) {
    const places = Object.entries(failure.params ?? {})
      .filter(([name]) => !NOT_PLACES.has(name))
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([name, value]) => `${name}: ${value}`)
    return {
      title: t(`runs.pack.platformFailure.${failure.platform}`),
      detail: places.length ? places.join(' · ') : undefined,
      output: failure.params?.[OUTPUT]?.trim() || undefined,
    }
  }
  return { title: fillText(texts?.[`failures.${failure.key}`] ?? failure.key, failure.params) }
}

// A test's words: its inputs are named by the package that declared each
// of them, under "<test>/"; everything else is the package's own word.
export function testTexts(
  texts: ReadonlyMap<string, string>,
  test: string
): ReadonlyMap<string, string> {
  const prefix = `${test}/`
  // The package's words first: a test's own word wins whatever order they came in.
  const own = new Map([...texts].filter(([word]) => !word.includes('/')))
  for (const [word, text] of texts) {
    if (word.startsWith(prefix)) own.set(word.slice(prefix.length), text)
  }
  return own
}

// The package's word for one input of a test, or the key while the words are
// not read or the package has none.
export function inputWord(
  texts: ReadonlyMap<string, string> | undefined,
  test: string,
  key: string
): string {
  return (texts && testTexts(texts, test).get(`inputs.${key}`)) ?? key
}
