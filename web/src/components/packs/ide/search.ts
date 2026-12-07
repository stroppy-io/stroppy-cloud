// Search over the package's texts (the Find tool window) and the fuzzy
// matching of Search Everywhere.

export interface FindOptions {
  matchCase: boolean
  words: boolean
  regex: boolean
}

export interface Match {
  file: string
  // 1-based line and column, as the editor counts them.
  line: number
  column: number
  length: number
  // The line's text, for the preview.
  preview: string
}

export type FindResult = { ok: true; matches: Match[] } | { ok: false; error: 'regex' }

const ESCAPE = /[.*+?^${}()|[\]\\]/g

// pattern is the query as a global regular expression, null when the query
// is empty or an invalid regex.
export function pattern(query: string, options: FindOptions): RegExp | null {
  if (query === '') return null
  let source = options.regex ? query : query.replace(ESCAPE, '\\$&')
  if (options.words) source = `\\b${source}\\b`
  try {
    return new RegExp(source, options.matchCase ? 'gu' : 'giu')
  } catch {
    return null
  }
}

// MAX_MATCHES bounds a search: a one-letter query over a big package must
// not freeze the page.
export const MAX_MATCHES = 2000

// findInFiles is every match of the query in the texts, by file then line.
export function findInFiles(
  texts: Readonly<Record<string, string>>,
  query: string,
  options: FindOptions
): FindResult {
  if (query === '') return { ok: true, matches: [] }
  const re = pattern(query, options)
  if (!re) return { ok: false, error: 'regex' }
  const matches: Match[] = []
  for (const file of Object.keys(texts).sort()) {
    const lines = (texts[file] ?? '').split('\n')
    for (let index = 0; index < lines.length; index++) {
      const text = lines[index] ?? ''
      re.lastIndex = 0
      for (let m = re.exec(text); m; m = re.exec(text)) {
        if (m[0] === '') {
          re.lastIndex++
          continue
        }
        matches.push({
          file,
          line: index + 1,
          column: m.index + 1,
          length: m[0].length,
          preview: text,
        })
        if (matches.length >= MAX_MATCHES) return { ok: true, matches }
      }
    }
  }
  return { ok: true, matches }
}

// replaceIn is a text with every match replaced ($1 groups work with regex
// on), and how many were replaced.
export function replaceIn(
  text: string,
  query: string,
  replacement: string,
  options: FindOptions
): { text: string; count: number } {
  const re = pattern(query, options)
  if (!re) return { text, count: 0 }
  let count = 0
  const out = text.replace(re, (...args) => {
    count++
    if (!options.regex) return replacement
    const groups = args.slice(1, -2)
    return replacement.replace(/\$(\d)/g, (_, n: string) => String(groups[Number(n) - 1] ?? ''))
  })
  return { text: out, count }
}

// fuzzyScore ranks a candidate for a typed query the way IntelliJ's goto
// does: every query letter in order, consecutive runs and word starts
// first; null when the letters are not all there.
export function fuzzyScore(candidate: string, query: string): number | null {
  if (query === '') return 0
  const c = candidate.toLowerCase()
  const q = query.toLowerCase()
  let score = 0
  let at = 0
  let run = 0
  for (const letter of q) {
    const found = c.indexOf(letter, at)
    if (found < 0) return null
    const start = found === 0 || /[/_.\-\s]/.test(c[found - 1] ?? '')
    run = found === at ? run + 1 : 0
    score += 1 + run * 2 + (start ? 3 : 0) - Math.min(found - at, 5) * 0.1
    at = found + 1
  }
  return score - c.length * 0.01
}
