import { z } from 'zod'
import { decodeBase64 } from './base64'

const dictionary = z.record(z.string(), z.string())

/** A release file on the wire: sha256 + base64 bytes. */
export interface TextFile {
  sha256: string
  content: string
}

// The texts of one language of a package release, by their flat key;
// `directory` is the manifest's `locales`. A missing or damaged dictionary
// is no dictionary, so a caller falls back to the keys.
export function releaseTexts(
  files: Readonly<Record<string, TextFile>>,
  directory: string,
  language: string
): ReadonlyMap<string, string> | undefined {
  const file = files[`${directory}/${language.split('-')[0]}.json`]
  if (!file) return
  try {
    const parsed = dictionary.safeParse(JSON.parse(decodeBase64(file.content)))
    if (parsed.success) return new Map(Object.entries(parsed.data))
  } catch {
    /* A damaged blob is not a dictionary; never print its contents. */
  }
}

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
