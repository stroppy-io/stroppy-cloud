// The address of a test and what a list shows of inputs. Pure: the
// pages of presets, matrices and the gallery render it.
import type { PackPackage } from '@api/queries/packs'

const address = /^([a-z0-9][a-z0-9_-]*)\/([a-z0-9][a-z0-9_-]*)@([^/@]+)$/

// A test address names a test and its line: a major (`v1`: the newest stable
// release of it, resolved at every launch) or one exact release (`1.3.1`,
// `1.4.0-rc.2`).
export interface TestAddress {
  owner: string
  name: string
  line: string
}

export function parseTestAddress(value: string): TestAddress | undefined {
  const match = address.exec(value.trim())
  return match ? { owner: match[1], name: match[2], line: match[3] } : undefined
}

export function testAddress(at: TestAddress): string {
  return `${at.owner}/${at.name}@${at.line}`
}

// The test itself, whatever its release: what a list of runs is filtered by.
export const testName = (at: Pick<TestAddress, 'owner' | 'name'>) => `${at.owner}/${at.name}`

export const onMajorLine = (at: TestAddress) => at.line.startsWith('v')

// The line a new preset or launch follows: the newest stable major, or,
// before the first stable release, the newest one exactly.
export function newestLine(test: Pick<PackPackage, 'latest' | 'versions'>): string | undefined {
  return test.latest ? `v${test.latest.split('.')[0]}` : test.versions[0]?.version
}

// The release whose test form the inputs follow: the pinned one, or, on a
// major line, the test's newest stable release (none before the first).
export function formRelease(
  at: TestAddress,
  test: Pick<PackPackage, 'latest'> | undefined
): string | undefined {
  return onMajorLine(at) ? test?.latest || undefined : at.line
}

// A test's text by its key in the dictionary, when the test has it.
export type TextLookup = (text: string) => string | undefined

// What a list shows of an input as text: a scalar, or a list of scalars as
// its items joined. Nothing for a structured value — the list of a test's
// runs, an object, a list holding one — which would be a JSON line in a
// chip or a table cell, and for an empty list.
function listText(value: unknown): string | undefined {
  if (typeof value !== 'object' || value === null) return String(value)
  if (!Array.isArray(value) || value.length === 0) return undefined
  if (value.some((item) => typeof item === 'object' && item !== null)) return undefined
  return value.join(', ')
}

// The inputs a list shows, as `key` and text pairs, by key: a stored object
// has no order of its own, and what a list shows stays the same from one
// read to the next.
export function inputEntries(
  inputs: Record<string, unknown> | undefined,
  // The test's words (`inputs.<key>`, `inputs.<key>.<value>`); the key and
  // the value themselves where there is none.
  word: TextLookup = () => undefined
): [string, string][] {
  const pairs: [string, string][] = []
  for (const [key, value] of Object.entries(inputs ?? {})) {
    const text = listText(value)
    if (text !== undefined) pairs.push([key, text])
  }
  return pairs
    .sort(([left], [right]) => left.localeCompare(right))
    .map(([key, text]) => [word(`inputs.${key}`) || key, word(`inputs.${key}.${text}`) || text])
}

// What a list shows of inputs: the first few as `key: value`, then how many
// structured ones stay unsaid. An empty list says nothing and counts for
// nothing: nothing was chosen.
export function inputSummary(
  inputs: Record<string, unknown> | undefined,
  shown = 3,
  word?: TextLookup
): string {
  const entries = inputEntries(inputs, word).map(([name, value]) => `${name}: ${value}`)
  const unsaid = Object.values(inputs ?? {}).filter(
    (value) => listText(value) === undefined && !(Array.isArray(value) && value.length === 0)
  ).length
  const rest = entries.length - Math.min(shown, entries.length) + unsaid

  return [...entries.slice(0, shown), ...(rest > 0 ? [`+${rest}`] : [])].join(', ')
}
