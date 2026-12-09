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

// The scalar inputs as `key` and text pairs, by key: a stored object has no
// order of its own, and what a list shows stays the same from one read to
// the next. A structured value — the list of a test's runs, an object — is
// left out: printed, it would be a JSON line in a chip or a table cell.
export function inputEntries(inputs: Record<string, unknown> | undefined): [string, string][] {
  return Object.entries(inputs ?? {})
    .flatMap(([key, value]): [string, string][] =>
      structured(value) ? [] : [[key, String(value)]]
    )
    .sort(([left], [right]) => left.localeCompare(right))
}

// What a list shows of inputs: the first few as `key: value`, then how many
// more there are, structured ones included.
export function inputSummary(inputs: Record<string, unknown> | undefined, shown = 3): string {
  const entries = inputEntries(inputs).map(([key, value]) => `${key}: ${value}`)
  const rest = Object.values(inputs ?? {}).length - Math.min(shown, entries.length)

  return [...entries.slice(0, shown), ...(rest > 0 ? [`+${rest}`] : [])].join(', ')
}

function structured(value: unknown): boolean {
  return typeof value === 'object' && value !== null
}
