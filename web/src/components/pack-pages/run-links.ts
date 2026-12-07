import type { Artifact, Schemas } from '@api/types'
import type { TimeRange } from '@grafana/data'
import { rawToSearch } from '@helpers/time-range'

export interface PackRunLinks {
  slug: string
  id: string
  // The run's saved artifacts by declared file key. Never infer a blob or
  // download URL from a filename supplied by the package.
  files: ReadonlyMap<string, string>
}

export function packRunLink(
  widget: Schemas['PackWidget'],
  run: PackRunLinks | undefined,
  range: TimeRange
) {
  if (!run) return
  const params = { slug: run.slug, id: run.id }
  if (widget.kind === 'logs') {
    const query = widget.params?.query
    return {
      to: '/t/$slug/runs/$id/logs' as const,
      params,
      search: {
        ...rawToSearch(range),
        ...(typeof query === 'string' && query ? { logsQL: query } : {}),
      },
    }
  }
  if (widget.kind === 'file_link') {
    const key = widget.params?.file
    const artifact = typeof key === 'string' ? run.files.get(key) : undefined
    if (artifact)
      return { to: '/t/$slug/runs/$id/artifacts' as const, params, search: { artifact } }
  }
}

const filePrefix = 'file-'

// The interpreter saves a declared file as an artifact named `file-<key>`
// (ctx.save in pipelines/internal/packrun/ctx.go). The value is that artifact's
// id; nothing is derived from a name the package chose.
export function packRunFiles(
  artifacts: readonly Pick<Artifact, 'id' | 'name'>[]
): PackRunLinks['files'] {
  const files = new Map<string, string>()
  for (const { id, name } of artifacts) {
    const key = name.startsWith(filePrefix) ? name.slice(filePrefix.length) : ''
    if (key) files.set(key, id)
  }
  return files
}
