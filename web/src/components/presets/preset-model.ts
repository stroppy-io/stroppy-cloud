// The model of a preset: the test address as it is stored and the body the
// API takes. Pure: the pages render it.
import type { PresetWrite } from '@api/queries/presets'
import type { Values } from '@components/schema/engine'
import { parseDocument } from '@helpers/yaml'
import { z } from 'zod'

export type Binding = NonNullable<PresetWrite['bind']>

// The draft is what a plain editor holds: the body's fields with the inputs
// and the profile open, so each has its own control.
export interface PresetDraft {
  name: string
  description: string
  test: string
  inputs: Values
  profile: string
  bind: Binding
}

export const emptyDraft: PresetDraft = {
  name: '',
  description: '',
  test: '',
  inputs: {},
  profile: '',
  bind: {},
}

export function writeOf(draft: PresetDraft): PresetWrite {
  const body: PresetWrite = {
    name: draft.name.trim(),
    test: draft.test.trim(),
    inputs: draft.inputs,
  }
  if (draft.description.trim()) body.description = draft.description.trim()
  if (draft.profile) body.provider_profile_id = draft.profile
  if (Object.keys(draft.bind).length > 0) body.bind = draft.bind
  return body
}

// Two bodies are the same preset when they read the same, key by key in
// one order: the form's `inputs` follow the form, a stored one the server.
export function sameWrite(a: PresetWrite | undefined, b: PresetWrite | undefined): boolean {
  return a !== undefined && b !== undefined && canonical(a) === canonical(b)
}

// A value as text with its keys sorted at every level.
export function canonical(value: unknown): string {
  return JSON.stringify(sortKeys(value))
}

function sortKeys(value: unknown): unknown {
  if (Array.isArray(value)) return value.map(sortKeys)
  if (value === null || typeof value !== 'object') return value
  const out: Record<string, unknown> = {}
  for (const key of Object.keys(value).sort()) {
    out[key] = sortKeys((value as Record<string, unknown>)[key])
  }
  return out
}

// The forms a binding takes: a role placed on an existing stand (optionally
// on named machines) and a resource reached at an endpoint the tenant owns.
export interface StandBinding {
  stand: string
  machines?: string[]
  reuse?: boolean
}

export interface ExternalBinding {
  endpoint: string
  secret?: string
}

// A binding with nothing in it is no binding.
export function bindingOf(parts: {
  machines?: Binding['machines']
  stands?: Record<string, StandBinding>
  external?: Record<string, ExternalBinding>
}): Binding {
  const bind: Binding = {}
  if (parts.machines && Object.keys(parts.machines).length > 0) bind.machines = parts.machines
  if (parts.stands && Object.keys(parts.stands).length > 0) bind.stands = parts.stands
  if (parts.external && Object.keys(parts.external).length > 0) bind.external = parts.external
  return bind
}

// A keyed list with one entry replaced, or removed when absent.
export function patchEntry<T>(
  entries: [string, T][],
  key: string,
  next: T | undefined
): Record<string, T> {
  const out: Record<string, T> = {}
  for (const [name, entry] of entries) {
    if (name !== key) out[name] = entry
  }
  if (next !== undefined) out[key] = next
  return out
}

// A keyed list with one key renamed.
export function renameEntry<T>(
  entries: [string, T][],
  from: string,
  to: string
): Record<string, T> {
  const out: Record<string, T> = {}
  for (const [name, entry] of entries) out[name === from ? to : name] = entry
  return out
}

export function validationInput(preset: PresetWrite | undefined) {
  if (!preset) return undefined
  const { test, inputs, bind, provider_profile_id, run_timeout } = preset
  return { test, inputs, bind, provider_profile_id, run_timeout }
}

// A pasted or dropped document is read before it is sent: the kind is the
// preset's and the spec is there.
const presetDocument = z.object({
  api_version: z.string().default('stroppy.io/v1'),
  kind: z.literal('Preset'),
  metadata: z.object({ name: z.string(), description: z.string().optional() }).optional(),
  spec: z.record(z.string(), z.json()),
})

export type PresetDocument = z.infer<typeof presetDocument>

// A document's reading is a value: the document, or why it is not one
// (nothing pasted, text that is no YAML or JSON, or not a preset's shape).
export type PresetDocumentRead =
  | { ok: true; document: PresetDocument }
  | { ok: false; reason: 'empty' | 'syntax' | 'shape'; detail: string }

export function readPresetDocument(text: string): PresetDocumentRead {
  if (!text.trim()) return { ok: false, reason: 'empty', detail: '' }
  let raw: unknown
  try {
    raw = parseDocument(text)
  } catch (e) {
    return { ok: false, reason: 'syntax', detail: e instanceof Error ? e.message : String(e) }
  }
  const parsed = presetDocument.safeParse(raw)
  return parsed.success
    ? { ok: true, document: parsed.data }
    : { ok: false, reason: 'shape', detail: parsed.error.issues[0]?.message ?? '' }
}
