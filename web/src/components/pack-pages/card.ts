import type { Schemas } from '@api/types'
import { z } from 'zod'

const privacy = z.object({
  fields: z.array(z.object({ name: z.string(), secret: z.boolean().optional() })),
})

// A card only receives display strings. Do not pass a secret's default to
// its renderer, even if the field metadata is missing or ambiguous.
export function cardInputs(
  inputs: readonly Schemas['PackInput'][],
  schema: Schemas['PackTestManifest']['schema']
): ReadonlyMap<string, string> {
  const parsed = privacy.safeParse(schema)
  const visible = new Map<string, boolean>()
  for (const field of parsed.data?.fields ?? [])
    visible.set(field.name, !visible.has(field.name) && !field.secret)
  return new Map(
    inputs.map((input) => {
      if (visible.get(input.key) !== true) return [input.key, '••••']
      const value = input.default
      return [
        input.key,
        typeof value === 'string'
          ? value
          : typeof value === 'boolean' || typeof value === 'number'
            ? String(value)
            : '—',
      ]
    })
  )
}

export function inputRows(
  values: ReadonlyMap<string, string>,
  texts: ReadonlyMap<string, string>,
  keys: Iterable<string> = values.keys()
) {
  return Array.from(keys, (key) => ({
    label: texts.get(`inputs.${key}`) ?? key,
    value: values.get(key) === '' ? '""' : (values.get(key) ?? '—'),
  }))
}

export function requiresRun(widget: Schemas['PackWidget']): boolean {
  if (widget.kind === 'grid') return !!widget.children?.length && widget.children.every(requiresRun)
  return widget.kind !== 'fmt' && (!!widget.sources?.length || widget.kind === 'kv')
}
