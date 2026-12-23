import { z } from 'zod'
// schemapb protoJSON schema model + the tiny expression engine used by `when`.
export interface ChoiceValue {
  stringValue?: string
  int64Value?: string
  boolValue?: boolean
  doubleValue?: number
}

export interface SchemaField {
  name: string
  title?: string
  description?: string
  group?: string
  required?: boolean
  when?: string
  computed?: boolean
  secret?: boolean
  immutable?: boolean
  deprecated?: boolean
  nullable?: boolean
  unit?: string
  examples?: ChoiceValue[]
  placeholder?: string
  string?: {
    default?: string
    minLen?: string
    maxLen?: string
    pattern?: string
    multiline?: boolean
  }
  int64?: { default?: string; gte?: string; lte?: string; gt?: string; lt?: string }
  uint64?: { default?: string; gte?: string; lte?: string }
  double?: { default?: number; gte?: number; lte?: number; gt?: number; lt?: number }
  bool?: { default?: boolean }
  duration?: { default?: string; gte?: string; lte?: string }
  timestamp?: Record<string, never>
  json?: Record<string, never>
  choice?: {
    default?: ChoiceValue
    options: { label?: string; value: ChoiceValue; description?: string }[]
  }
  list?: {
    items?: SchemaField[]
    item?: SchemaField
    maxItems?: string
    minItems?: string
    unique?: boolean
  }
  map?: { valueField?: SchemaField; maxEntries?: string }
  object?: { schema?: { fields: SchemaField[] }; fields?: SchemaField[] }
  oneOf?: {
    discriminator: string
    variants: Record<string, { fields: SchemaField[]; title?: string }>
  }
  ref?: { name: string }
  rules?: { id?: string; expr: string; message?: string }[]
}

export interface Schema {
  title?: string
  description?: string
  fields: SchemaField[]
  coerce?: boolean
}

export type Values = Record<string, unknown>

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

// A schemapb descriptor as the server sends it (a package's launch form, a
// provider's settings): every field kind the form renders. Parsed once at the
// boundary, so the form trusts its types.
const field: z.ZodType<SchemaField> = z.lazy(() =>
  z.object({
    // A list's item is a field without a name of its own.
    name: z.string().default(''),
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

export function parseSchema(raw: unknown): Schema | undefined {
  const parsed = schema.safeParse(raw)
  return parsed.success ? parsed.data : undefined
}

// A plain object read as form values; anything else is no values.
export function asValues(v: unknown): Values {
  return v !== null && typeof v === 'object' && !Array.isArray(v)
    ? Object.fromEntries(Object.entries(v))
    : {}
}

export function choiceRaw(v: ChoiceValue | undefined): unknown {
  if (!v) return undefined
  if (v.stringValue !== undefined) return v.stringValue
  if (v.int64Value !== undefined) return Number(v.int64Value)
  if (v.boolValue !== undefined) return v.boolValue
  if (v.doubleValue !== undefined) return v.doubleValue
  return undefined
}

export function fieldKind(f: SchemaField): string {
  for (const k of [
    'string',
    'int64',
    'uint64',
    'double',
    'bool',
    'duration',
    'timestamp',
    'json',
    'choice',
    'list',
    'map',
    'object',
    'oneOf',
    'ref',
  ] as const)
    if (f[k] !== undefined) return k
  return 'string'
}

export function fieldDefault(f: SchemaField): unknown {
  if (f.string?.default !== undefined) return f.string.default
  if (f.int64?.default !== undefined) return Number(f.int64.default)
  if (f.uint64?.default !== undefined) return Number(f.uint64.default)
  if (f.double?.default !== undefined) return f.double.default
  if (f.bool?.default !== undefined) return f.bool.default
  if (f.duration?.default !== undefined) return f.duration.default
  if (f.choice?.default) return choiceRaw(f.choice.default)
  if (f.object) return defaults(objectFields(f))
  if (f.list) return []
  if (f.map) return {}
  if (f.oneOf) {
    const first = Object.keys(f.oneOf.variants)[0]
    return first
      ? { [f.oneOf.discriminator]: first, ...defaults(f.oneOf.variants[first].fields) }
      : {}
  }
  if (f.bool) return false
  return undefined
}

// The fields whose value is not the one the form starts with: the given
// default (a list or map an input starts with, which the schema cannot hold),
// else the schema's own.
export function changedFields(
  fields: SchemaField[],
  values: Values,
  given: Values = {}
): SchemaField[] {
  return fields.filter(
    (f) =>
      JSON.stringify(values[f.name]) !==
      JSON.stringify(f.name in given ? given[f.name] : fieldDefault(f))
  )
}

export function objectFields(f: SchemaField): SchemaField[] {
  return f.object?.schema?.fields ?? f.object?.fields ?? []
}

export function listItem(f: SchemaField): SchemaField | undefined {
  return f.list?.item ?? f.list?.items?.[0]
}

// Values object with every field's default filled in (deep).
export function defaults(fields: SchemaField[]): Values {
  const out: Values = {}
  for (const f of fields) {
    const d = fieldDefault(f)
    if (d !== undefined) out[f.name] = d
  }
  return out
}

export function applyDefaults(fields: SchemaField[], value: Values | undefined): Values {
  return { ...defaults(fields), ...(value ?? {}) }
}

// --- `when` expressions: a CEL subset — `root.a == "x"`, `root.b`, `!root.c`, `&&`, `||`, `!=`, `>`, `<`, `root.a in ["x", "y"]`, parentheses.
type Tok = { t: 'id' | 'str' | 'num' | 'op' | 'lp' | 'rp' | 'lb' | 'rb' | 'comma'; v: string }
const marks: Record<string, Tok['t']> = { '(': 'lp', ')': 'rp', '[': 'lb', ']': 'rb', ',': 'comma' }

function tokenize(src: string): Tok[] {
  const out: Tok[] = []
  let i = 0
  while (i < src.length) {
    const c = src[i]
    if (/\s/.test(c)) {
      i++
      continue
    }
    const mark = marks[c]
    if (mark) {
      out.push({ t: mark, v: c })
      i++
      continue
    }
    if (c === '"' || c === "'") {
      const j = src.indexOf(c, i + 1)
      out.push({ t: 'str', v: src.slice(i + 1, j < 0 ? src.length : j) })
      i = j < 0 ? src.length : j + 1
      continue
    }
    const two = src.slice(i, i + 2)
    if (['==', '!=', '&&', '||', '>=', '<='].includes(two)) {
      out.push({ t: 'op', v: two })
      i += 2
      continue
    }
    if ('!<>'.includes(c)) {
      out.push({ t: 'op', v: c })
      i++
      continue
    }
    const m = src.slice(i).match(/^-?\d+(\.\d+)?/)
    if (m) {
      out.push({ t: 'num', v: m[0] })
      i += m[0].length
      continue
    }
    const id = src.slice(i).match(/^[A-Za-z_][A-Za-z0-9_.]*/)
    if (id) {
      out.push({ t: id[0] === 'in' ? 'op' : 'id', v: id[0] })
      i += id[0].length
      continue
    }
    i++
  }
  return out
}

function lookup(path: string, root: Values, self: Values): unknown {
  const parts = path.split('.')
  let cur: unknown = parts[0] === 'root' ? root : parts[0] === 'this' ? self : self
  const rest = parts[0] === 'root' || parts[0] === 'this' ? parts.slice(1) : parts
  for (const p of rest) {
    if (cur && typeof cur === 'object') cur = asValues(cur)[p]
    else return undefined
  }
  return cur
}

// Equality as a coerced schema reads it: "3" equals 3, a missing value equals
// null; values of one type compare as they are.
function looseEqual(a: unknown, b: unknown): boolean {
  const none = (v: unknown) => v === null || v === undefined
  if (none(a) || none(b)) return none(a) && none(b)
  if (typeof a === typeof b) return a === b
  const scalar = (v: unknown) => ['number', 'string', 'boolean'].includes(typeof v)
  return scalar(a) && scalar(b) ? Number(a) === Number(b) : false
}

export function evalWhen(expr: string | undefined, root: Values, self: Values = root): boolean {
  if (!expr) return true
  const toks = tokenize(expr)
  let pos = 0
  const peek = () => toks[pos]
  const next = () => toks[pos++]
  const primary = (): unknown => {
    const tk = next()
    if (!tk) return undefined
    if (tk.t === 'lp') {
      const v = or()
      if (peek()?.t === 'rp') next()
      return v
    }
    if (tk.t === 'lb') {
      const items: unknown[] = []
      while (peek() && peek().t !== 'rb') {
        items.push(or())
        if (peek()?.t === 'comma') next()
      }
      next()
      return items
    }
    if (tk.t === 'op' && tk.v === '!') return !primary()
    if (tk.t === 'str') return tk.v
    if (tk.t === 'num') return Number(tk.v)
    if (tk.t === 'id') {
      if (tk.v === 'true') return true
      if (tk.v === 'false') return false
      return lookup(tk.v, root, self)
    }
    return undefined
  }
  const cmp = (): unknown => {
    let l = primary()
    while (peek()?.t === 'op' && ['==', '!=', '>', '<', '>=', '<=', 'in'].includes(peek().v)) {
      const op = next().v
      const r = primary()
      const left = l
      if (op === '==') l = looseEqual(l, r)
      else if (op === 'in') l = Array.isArray(r) && r.some((one) => looseEqual(left, one))
      else if (op === '!=') l = !looseEqual(l, r)
      else if (op === '>') l = Number(l) > Number(r)
      else if (op === '<') l = Number(l) < Number(r)
      else if (op === '>=') l = Number(l) >= Number(r)
      else if (op === '<=') l = Number(l) <= Number(r)
    }
    return l
  }
  const and = (): unknown => {
    let l = cmp()
    while (peek()?.t === 'op' && peek().v === '&&') {
      next()
      const r = cmp()
      l = !!l && !!r
    }
    return l
  }
  const or = (): unknown => {
    let l = and()
    while (peek()?.t === 'op' && peek().v === '||') {
      next()
      const r = and()
      l = !!l || !!r
    }
    return l
  }
  return !!or()
}

// Client-side pre-validation mirroring the server's basic constraints (required/bounds/pattern).
export function validateLocal(
  fields: SchemaField[],
  values: Values,
  root: Values = values,
  prefix = ''
): Record<string, string> {
  const errors: Record<string, string> = {}
  for (const f of fields) {
    if (!evalWhen(f.when, root, values)) continue
    const path = prefix ? `${prefix}.${f.name}` : f.name
    const v = values[f.name]
    const empty = v === undefined || v === null || v === ''
    if (f.required && empty && !f.computed) errors[path] = 'required'
    if (empty) continue
    if (f.int64 || f.uint64) {
      const n = Number(v)
      if (!Number.isInteger(n)) errors[path] = 'integer'
      else {
        const s = f.int64 ?? f.uint64
        if (s?.gte !== undefined && n < Number(s.gte)) errors[path] = `gte:${s.gte}`
        if (s?.lte !== undefined && n > Number(s.lte)) errors[path] = `lte:${s.lte}`
        if (f.int64?.gt !== undefined && n <= Number(f.int64.gt)) errors[path] = `gt:${f.int64.gt}`
        if (f.int64?.lt !== undefined && n >= Number(f.int64.lt)) errors[path] = `lt:${f.int64.lt}`
      }
    }
    if (f.double) {
      const n = Number(v)
      if (Number.isNaN(n)) errors[path] = 'number'
      else {
        if (f.double.gte !== undefined && n < f.double.gte) errors[path] = `gte:${f.double.gte}`
        if (f.double.lte !== undefined && n > f.double.lte) errors[path] = `lte:${f.double.lte}`
        if (f.double.gt !== undefined && n <= f.double.gt) errors[path] = `gt:${f.double.gt}`
      }
    }
    if (f.string && typeof v === 'string') {
      if (f.string.minLen && v.length < Number(f.string.minLen))
        errors[path] = `minLen:${f.string.minLen}`
      if (f.string.maxLen && v.length > Number(f.string.maxLen))
        errors[path] = `maxLen:${f.string.maxLen}`
      if (f.string.pattern) {
        try {
          if (!new RegExp(f.string.pattern).test(v)) errors[path] = `pattern:${f.string.pattern}`
        } catch {
          // invalid pattern in schema — skip
        }
      }
    }
    if (f.object && v && typeof v === 'object')
      Object.assign(errors, validateLocal(objectFields(f), asValues(v), root, path))
    if (f.oneOf && v && typeof v === 'object') {
      const disc = asValues(v)[f.oneOf.discriminator]
      const variant = typeof disc === 'string' ? f.oneOf.variants[disc] : undefined
      if (variant) Object.assign(errors, validateLocal(variant.fields, asValues(v), root, path))
    }
  }
  return errors
}

export function groupFields(fields: SchemaField[]): { group: string; fields: SchemaField[] }[] {
  const out: { group: string; fields: SchemaField[] }[] = []
  for (const f of fields) {
    const g = f.group ?? ''
    let bucket = out.find((b) => b.group === g)
    if (!bucket) {
      bucket = { group: g, fields: [] }
      out.push(bucket)
    }
    bucket.fields.push(f)
  }
  return out
}
