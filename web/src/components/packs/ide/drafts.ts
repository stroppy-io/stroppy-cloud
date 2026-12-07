// Drafts are the editor's unsaved work: the package's text files as the
// user holds them, kept per user, tenant, package and base version in the
// browser (@lib/pack-drafts), so a reload, a navigation or a closed tab
// keeps them. A null is a deleted file; a path missing here is the
// registry's file as it is.

import type { Drafts } from '@lib/pack-drafts'

export type { DraftStore, Drafts } from '@lib/pack-drafts'

// applyDrafts is the working set: the base files with the drafts applied
// (a modified or added text in, a deleted file out).
export function applyDrafts(base: Record<string, string>, drafts: Drafts): Record<string, string> {
  const out: Record<string, string> = {}
  for (const [path, text] of Object.entries(base)) {
    const draft = drafts[path]
    if (draft === null) continue
    out[path] = draft ?? text
  }
  for (const [path, draft] of Object.entries(drafts)) {
    if (draft !== null && !(path in base)) out[path] = draft
  }
  return out
}

// draftsOf is the delta of the working files against the base: exactly what
// the store keeps, so a file back at its base text stops being a draft.
export function draftsOf(
  base: Record<string, string>,
  workingFiles: Record<string, string>
): Drafts {
  const out: Drafts = {}
  for (const [path, text] of Object.entries(workingFiles)) {
    if (base[path] !== text) out[path] = text
  }
  for (const path of Object.keys(base)) {
    if (!(path in workingFiles)) out[path] = null
  }
  return out
}

// Monaco may still own edits when navigation cancels the autosave timer.
// Apply them to this session's delta, not to whichever overlay is open next.
export function snapshotDrafts(
  base: Record<string, string>,
  drafts: Drafts,
  pending: Iterable<readonly [string, string]>
): Drafts {
  const result = { ...drafts }
  for (const [path, text] of pending) {
    if (drafts[path] === null) continue
    if (base[path] === text) delete result[path]
    else result[path] = text
  }
  return result
}
