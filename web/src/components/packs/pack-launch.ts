import type { Schemas } from '@api/types'
import {
  choiceRaw,
  parseSchema,
  type Schema,
  type SchemaField,
  type Values,
} from '@components/schema/engine'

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
  const parsed = parseSchema(raw)
  if (!parsed) return
  return { fields: parsed.fields.map((f) => localized(f, f.name, texts)) }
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
  inputs: Values,
  bind: Schemas['PackRunBinding'] = {},
  // The run's bound as a Go duration; empty: the installation's.
  runTimeout = ''
): Schemas['PackRunInput'] {
  return {
    test: `${release.owner}/${release.name}@${release.version}/${test}`,
    inputs,
    provider_profile_id: profile,
    ...(Object.keys(bind).length > 0 ? { bind } : {}),
    ...(runTimeout.trim() ? { run_timeout: runTimeout.trim() } : {}),
  }
}
