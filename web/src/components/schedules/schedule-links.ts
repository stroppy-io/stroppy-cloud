import type { Schedule, Schemas } from '@api/types'
import type { IconName } from '@grafana/data'

const targets = {
  preset: '/t/$slug/presets/$id',
  matrix: '/t/$slug/matrices/$id',
} as const satisfies Record<Schedule['target']['kind'], string>

const runs = {
  run: '/t/$slug/runs/$id',
  matrix_run: '/t/$slug/matrix-runs/$id',
} as const satisfies Record<Schemas['ScheduleRunRef']['kind'], string>

export const scheduleTargetIcon = {
  preset: 'bookmark',
  matrix: 'layer-group',
} as const satisfies Record<Schedule['target']['kind'], IconName>

export function scheduleTargetLink(slug: string, target: Pick<Schedule['target'], 'kind' | 'id'>) {
  return { to: targets[target.kind], params: { slug, id: target.id } }
}

export function scheduleRunLink(
  slug: string,
  target: Pick<Schemas['ScheduleRunRef'], 'kind' | 'id'>
) {
  return { to: runs[target.kind], params: { slug, id: target.id } }
}
