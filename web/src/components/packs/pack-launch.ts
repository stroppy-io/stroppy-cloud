import type { Schemas } from '@api/types'
import type { Schema, Values } from '@components/schema/engine'
import { z } from 'zod'

const str = z.string().optional()
const bool = z.boolean().optional()
const choiceValue = z.object({
  stringValue: str,
  int64Value: str,
  boolValue: bool,
  doubleValue: z.number().optional(),
})

// The ABI's launch inputs use only these schema field variants. Parse the
// released descriptor before giving it to the shared form renderer.
const schema = z.object({
  fields: z.array(
    z.object({
      name: z.string(),
      title: str,
      group: str,
      description: str,
      required: bool,
      when: str,
      secret: bool,
      string: z
        .object({ default: str, pattern: str, minLen: str, maxLen: str, multiline: bool })
        .optional(),
      int64: z.object({ default: str, gte: str, lte: str }).optional(),
      double: z
        .object({
          default: z.number().optional(),
          gte: z.number().optional(),
          lte: z.number().optional(),
        })
        .optional(),
      duration: z.object({ default: str, gte: str, lte: str }).optional(),
      bool: z.object({ default: bool }).optional(),
      choice: z
        .object({
          default: choiceValue.optional(),
          options: z.array(z.object({ value: choiceValue, label: str, description: str })),
        })
        .optional(),
      json: z.object({}).optional(),
    })
  ),
})

export function packLaunchSchema(
  raw: unknown,
  texts: ReadonlyMap<string, string>
): Schema | undefined {
  const parsed = schema.safeParse(raw)
  if (!parsed.success) return
  return {
    fields: parsed.data.fields.map((field) => {
      const title = texts.get(`inputs.${field.name}`)
      const description =
        field.description === `Input ${field.name}.` ? undefined : field.description
      return title || field.description
        ? { ...field, title: title ?? field.title, description }
        : field
    }),
  }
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
