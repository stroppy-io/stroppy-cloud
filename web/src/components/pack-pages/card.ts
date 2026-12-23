import type { Schemas } from '@api/types'
import { formatDuration } from '@helpers/format'
import { z } from 'zod'

const privacy = z.object({
  fields: z.array(z.object({ name: z.string(), secret: z.boolean().optional() })),
})

// The words a default reads in: the release's own texts and the console's yes and no.
export interface ValueWords {
  texts: ReadonlyMap<string, string>
  yes: string
  no: string
}

function valueWord({ key, kind, default: value }: Schemas['PackInput'], words: ValueWords): string {
  if (typeof value === 'boolean') return value ? words.yes : words.no
  if (typeof value === 'number') return String(value)
  if (typeof value !== 'string') return '—'
  if (kind === 'duration') return formatDuration(value)
  return words.texts.get(`inputs.${key}.${value}`) ?? value
}

// A card only receives display strings. Do not pass a secret's default to
// its renderer, even if the field metadata is missing or ambiguous.
export function cardInputs(
  inputs: readonly Schemas['PackInput'][],
  schema: Schemas['PackTestManifest']['schema'],
  words: ValueWords
): ReadonlyMap<string, string> {
  const parsed = privacy.safeParse(schema)
  const visible = new Map<string, boolean>()
  for (const field of parsed.data?.fields ?? [])
    visible.set(field.name, !visible.has(field.name) && !field.secret)
  return new Map(
    inputs.map((input) => [
      input.key,
      visible.get(input.key) === true ? valueWord(input, words) : '••••',
    ])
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
