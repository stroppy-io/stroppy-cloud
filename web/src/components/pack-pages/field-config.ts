import type { Schemas } from '@api/types'
import {
  type DataFrame,
  FieldColorModeId,
  type FieldConfig,
  FieldMatcherID,
  FieldType,
  type GrafanaTheme2,
  getDisplayProcessor,
  getFieldMatcher,
  ThresholdsMode,
} from '@grafana/data'
import { grafanaUnit } from '@helpers/format'
import { z } from 'zod'

const colour = z.string().min(1)
const options = z.strictObject({
  unit: z.string().optional(),
  decimals: z.number().int().min(0).max(100).optional(),
  min: z.number().optional(),
  max: z.number().optional(),
  thresholds: z
    .union([
      z.array(z.tuple([z.number(), colour])),
      z.object({
        mode: z.enum(ThresholdsMode),
        steps: z.array(z.object({ value: z.number().nullable(), color: colour })),
      }),
    ])
    .optional(),
  color: z.union([colour, z.object({ mode: colour, fixedColor: colour.optional() })]).optional(),
})
const matcher = z.discriminatedUnion('id', [
  z.object({ id: z.literal(FieldMatcherID.byName), options: z.string() }),
  z.object({ id: z.literal(FieldMatcherID.byFrameRefID), options: z.string() }),
  z.object({ id: z.literal(FieldMatcherID.byType), options: z.enum(FieldType) }),
  z.object({
    id: z.literal(FieldMatcherID.byNames),
    options: z.object({
      names: z.array(z.string()),
      mode: z.enum(['include', 'exclude']).optional(),
    }),
  }),
])
const manifest = options.extend({
  overrides: z
    .array(
      z.object({ matcher, properties: z.array(z.object({ id: options.keyof(), value: z.json() })) })
    )
    .optional(),
})

function patch(opts: z.infer<typeof options>, theme: GrafanaTheme2): FieldConfig {
  const out: FieldConfig = {}
  if (opts.min !== undefined) out.min = opts.min
  if (opts.max !== undefined) out.max = opts.max
  if (opts.decimals !== undefined) out.decimals = opts.decimals
  if (opts.unit !== undefined) out.unit = grafanaUnit(opts.unit)
  if (opts.thresholds) {
    const native = !Array.isArray(opts.thresholds) ? opts.thresholds : undefined
    const steps = Array.isArray(opts.thresholds)
      ? opts.thresholds.map(([value, color]) => ({ value, color }))
      : opts.thresholds.steps.map((s) => ({ ...s, value: s.value ?? -Infinity }))
    steps.sort((a, b) => a.value - b.value)
    if (steps[0]?.value !== -Infinity)
      steps.unshift({ value: -Infinity, color: theme.colors.text.secondary })
    out.thresholds = { mode: native?.mode ?? ThresholdsMode.Absolute, steps }
    out.color = { mode: FieldColorModeId.Thresholds }
  }
  const color = opts.color
  if (color)
    out.color =
      typeof color !== 'string'
        ? color
        : color === 'value'
          ? { mode: FieldColorModeId.Thresholds }
          : color === 'series'
            ? { mode: FieldColorModeId.PaletteClassicByName }
            : { mode: FieldColorModeId.Fixed, fixedColor: color }
  return out
}

// Standalone Grafana has no field editor registry. Apply only the ABI's
// numeric display settings; do not install package-supplied Grafana links,
// callbacks or expressions. A bad rule rejects the widget, not the page.
export function configureFrames(
  frames: DataFrame[],
  settings: Schemas['PackWidget']['field'],
  theme: GrafanaTheme2
): DataFrame[] | undefined {
  if (!settings) return frames
  const parsed = manifest.safeParse(settings)
  if (!parsed.success) return
  const defaults = patch(parsed.data, theme)
  const rules = []
  for (const rule of parsed.data.overrides ?? []) {
    const props = options.safeParse(Object.fromEntries(rule.properties.map((p) => [p.id, p.value])))
    if (!props.success) return
    rules.push({ match: getFieldMatcher(rule.matcher), config: patch(props.data, theme) })
  }
  const result = frames.map((frame) => ({
    ...frame,
    fields: frame.fields.map((f) => ({ ...f, state: { ...f.state } })),
  }))
  for (const frame of result)
    for (const field of frame.fields) {
      if (field.type !== FieldType.number) continue
      const config = { ...field.config, ...defaults }
      for (const rule of rules)
        if (rule.match(field, frame, result)) Object.assign(config, rule.config)
      if (
        typeof config.min === 'number' &&
        typeof config.max === 'number' &&
        config.min >= config.max
      )
        return
      field.config = config
      delete field.state.range
      field.display = getDisplayProcessor({ field, theme })
    }
  return result
}
