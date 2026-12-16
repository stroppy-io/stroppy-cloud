// The address of a package test and what a list shows of inputs. Pure: the
// pages of presets, matrices and the gallery render it.
import type { PackPackage } from '@api/queries/packs'

const address = /^([a-z0-9][a-z0-9_-]*)\/([a-z0-9][a-z0-9_-]*)@([^/]+)\/([a-z][a-z0-9_]*)$/

// A test address names a package, a line and the test's key. The line is a
// major (`v0`: the newest stable release of it, resolved at every launch)
// or one exact release (`0.3.1`, `0.4.0-rc.2`).
export interface TestAddress {
  owner: string
  name: string
  line: string
  key: string
}

export function parseTestAddress(value: string): TestAddress | undefined {
  const match = address.exec(value.trim())
  return match ? { owner: match[1], name: match[2], line: match[3], key: match[4] } : undefined
}

export function testAddress(at: TestAddress): string {
  return `${at.owner}/${at.name}@${at.line}/${at.key}`
}

export const onMajorLine = (at: TestAddress) => at.line.startsWith('v')

// The release whose test form the inputs follow: the pinned one, or, on a
// major line, the package's newest stable release (none before the first).
export function formRelease(at: TestAddress, pkg: PackPackage | undefined): string | undefined {
  return onMajorLine(at) ? pkg?.latest || undefined : at.line
}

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
export function inputEntries(inputs: Record<string, unknown> | undefined): [string, string][] {
  const pairs: [string, string][] = []
  for (const [key, value] of Object.entries(inputs ?? {})) {
    const text = listText(value)
    if (text !== undefined) pairs.push([key, text])
  }
  return pairs.sort(([left], [right]) => left.localeCompare(right))
}

// What a list shows of inputs: the first few as `key: value`, then how many
// structured ones stay unsaid. An empty list says nothing and counts for
// nothing: nothing was chosen.
export function inputSummary(
  inputs: Record<string, unknown> | undefined,
  shown = 3,
  // The package's word for an input; the key itself when there is none.
  name: (key: string) => string = (key) => key
): string {
  const entries = inputEntries(inputs).map(([key, value]) => `${name(key)}: ${value}`)
  const unsaid = Object.values(inputs ?? {}).filter(
    (value) => listText(value) === undefined && !(Array.isArray(value) && value.length === 0)
  ).length
  const rest = entries.length - Math.min(shown, entries.length) + unsaid

  return [...entries.slice(0, shown), ...(rest > 0 ? [`+${rest}`] : [])].join(', ')
}
