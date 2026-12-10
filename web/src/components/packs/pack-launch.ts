import type { Schemas } from '@api/types'
import { choiceRaw, type Schema, type SchemaField, type Values } from '@components/schema/engine'
import { z } from 'zod'

const str = z.string().optional()
const bool = z.boolean().optional()
const num = z.number().optional()
const choiceValue = z.object({
  stringValue: str,
  int64Value: str,
  boolValue: bool,
  doubleValue: num,
})
const bounds = z.object({ default: str, gte: str, lte: str, gt: str, lt: str })

// The launch form is a released schemapb descriptor: every field kind the
// package language builds. Parse it once before the shared form renderer.
const field: z.ZodType<SchemaField> = z.lazy(() =>
  z.object({
    name: z.string(),
    title: str,
    description: str,
    group: str,
    required: bool,
    when: str,
    secret: bool,
    immutable: bool,
    deprecated: bool,
    nullable: bool,
    unit: str,
    examples: z.array(choiceValue).optional(),
    string: z
      .object({ default: str, pattern: str, minLen: str, maxLen: str, multiline: bool })
      .optional(),
    int64: bounds.optional(),
    uint64: bounds.optional(),
    double: z.object({ default: num, gte: num, lte: num, gt: num, lt: num }).optional(),
    duration: bounds.optional(),
    bool: z.object({ default: bool }).optional(),
    json: z.object({}).optional(),
    choice: z
      .object({
        default: choiceValue.optional(),
        options: z.array(z.object({ value: choiceValue, label: str, description: str })),
      })
      .optional(),
    list: z
      .object({ items: z.array(field).optional(), minItems: str, maxItems: str, unique: bool })
      .optional(),
    map: z.object({ valueField: field.optional(), maxEntries: str }).optional(),
    object: z.object({ schema: z.object({ fields: z.array(field) }) }).optional(),
    oneOf: z
      .object({
        discriminator: z.string(),
        variants: z.record(z.string(), z.object({ fields: z.array(field).default([]) })),
      })
      .optional(),
    rules: z.array(z.object({ id: str, expr: z.string(), message: str })).optional(),
  })
)

const schema = z.object({ fields: z.array(field) })

// localized puts the package's words on a field and its nested fields:
// inputs.<path> titles, groups.<group> sections, oneof variant titles.
function localized(f: SchemaField, path: string, texts: ReadonlyMap<string, string>): SchemaField {
  const nested = (fields: SchemaField[]) =>
    fields.map((child) => localized(child, `${path}.${child.name}`, texts))
  const item = f.list?.items?.[0]
  const value = f.map?.valueField
  return {
    ...f,
    title: texts.get(`inputs.${path}`) ?? f.title,
    description: texts.get(`hints.${path}`),
    group: f.group ? (texts.get(`groups.${f.group}`) ?? f.group) : undefined,
    ...(f.object?.schema ? { object: { schema: { fields: nested(f.object.schema.fields) } } } : {}),
    ...(item?.object?.schema && f.list
      ? {
          list: {
            ...f.list,
            items: [{ ...item, object: { schema: { fields: nested(item.object.schema.fields) } } }],
          },
        }
      : {}),
    ...(f.map && value ? { map: { ...f.map, valueField: localized(value, path, texts) } } : {}),
    // A value the package wrote a word for is shown with it
    // (inputs.<path>.<value>); a technical name it did not is shown as it is.
    ...(f.choice
      ? {
          choice: {
            ...f.choice,
            options: f.choice.options.map((option) => {
              const label =
                texts.get(`inputs.${path}.${String(choiceRaw(option.value))}`) ?? option.label

              return label === undefined ? option : { ...option, label }
            }),
          },
        }
      : {}),
    ...(f.oneOf
      ? {
          oneOf: {
            ...f.oneOf,
            variants: Object.fromEntries(
              Object.entries(f.oneOf.variants).map(([key, variant]) => [
                key,
                {
                  title: texts.get(`inputs.${path}.${key}`) ?? key,
                  fields: nested(variant.fields),
                },
              ])
            ),
          },
        }
      : {}),
  }
}

export function packLaunchSchema(
  raw: unknown,
  texts: ReadonlyMap<string, string>
): Schema | undefined {
  const parsed = schema.safeParse(raw)
  if (!parsed.success) return
  return { fields: parsed.data.fields.map((f) => localized(f, f.name, texts)) }
}

// A test's words: its inputs are named by the package that declared each
// of them, under "<test>/"; everything else is the package's own word.
export function testTexts(
  texts: ReadonlyMap<string, string>,
  test: string
): ReadonlyMap<string, string> {
  const prefix = `${test}/`
  // The package's words first: a test's own word wins whatever order they came in.
  const own = new Map([...texts].filter(([word]) => !word.includes('/')))
  for (const [word, text] of texts) {
    if (word.startsWith(prefix)) own.set(word.slice(prefix.length), text)
  }
  return own
}

// A list, a map and a oneof keep their default on the input, not in the
// schema: the form starts from them.
const compound = new Set(['list', 'map', 'oneof'])

export function packLaunchValues(inputs: Schemas['PackInput'][]): Values {
  return Object.fromEntries(
    inputs
      .filter((input) => compound.has(input.kind) && input.default !== undefined)
      .map((input) => [input.key, input.default])
  )
}

export function packRunInput(
  release: { owner: string; name: string; version: string },
  test: string,
  profile: string,
  inputs: Values
): Schemas['PackRunInput'] {
  return {
    test: `${release.owner}/${release.name}@${release.version}/${test}`,
    inputs,
    provider_profile_id: profile,
  }
}
