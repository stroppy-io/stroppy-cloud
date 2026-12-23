// The publish flow's arithmetic: which versions the picker offers, what a
// publish sends (the working files with the manifest's version bumped), and
// which files differ from the base — the review before the publish.

import { nextRC } from '../lsp'
import { manifestFile, setManifestField } from './manifest-file'

const RC_LINE = /^(\d+\.\d+\.\d+)-rc\.(\d+)$/

export interface VersionChoice {
  version: string
  kind: 'next' | 'rc' | 'custom'
}

type Tuple = [number, number, number, number] | null

function rcTuple(version: string): Tuple {
  const m = RC_LINE.exec(version)
  if (!m || m[1] === undefined || m[2] === undefined) return null
  const [major = 0, minor = 0, patch = 0] = m[1].split('.').map(Number)
  return [major, minor, patch, Number(m[2])]
}

function compareTuple(a: Tuple, b: Tuple): number {
  if (a === null || b === null) return 0
  for (let i = 0; i < a.length; i++) {
    const diff = (b[i] ?? 0) - (a[i] ?? 0)
    if (diff !== 0) return diff
  }
  return 0
}

// versionCandidates puts the next rc of the latest release first, then the
// existing rc versions newest first (a release is never published over; the
// registry refuses it).
export function versionCandidates(latest: string, versions: readonly string[]): VersionChoice[] {
  const next = nextRC(latest)
  const rcs = versions
    .filter((version) => RC_LINE.test(version) && version !== next)
    .sort((a, b) => compareTuple(rcTuple(a), rcTuple(b)))
  return [
    { version: next, kind: 'next' },
    ...rcs.map((version): VersionChoice => ({ version, kind: 'rc' })),
  ]
}

export type PublishTexts =
  | { ok: true; texts: Record<string, string> }
  | { ok: false; reason: 'noManifest' }

// publishTexts is the body's text files: the working set, the
// manifest's version set to the one being published.
export function publishTexts(working: Record<string, string>, version: string): PublishTexts {
  const file = manifestFile(working)
  const manifest = file && working[file]
  if (!file || manifest === undefined) return { ok: false, reason: 'noManifest' }
  return {
    ok: true,
    texts: { ...working, [file]: setManifestField(manifest, 'version', version) },
  }
}

export type ChangeKind = 'added' | 'modified' | 'deleted'

export interface ChangedPath {
  path: string
  kind: ChangeKind
}

// changedPaths is the delta of the working set against the base, by path.
export function changedPaths(
  base: Record<string, string>,
  working: Record<string, string>
): ChangedPath[] {
  const out: ChangedPath[] = []
  for (const path of Object.keys(working).sort()) {
    if (base[path] === undefined) out.push({ path, kind: 'added' })
    else if (base[path] !== working[path]) out.push({ path, kind: 'modified' })
  }
  for (const path of Object.keys(base).sort()) {
    if (!(path in working)) out.push({ path, kind: 'deleted' })
  }
  return out
}
