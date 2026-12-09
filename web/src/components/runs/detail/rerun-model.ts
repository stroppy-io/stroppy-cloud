import type { RerunBody } from '@api/queries/runs'

export function rerunBody(value: { name: string; keep: string }): RerunBody {
  return { name: value.name.trim(), keep: value.keep.trim() }
}
