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

// The interpreter saves a declared file as an artifact named
// `<run id>-file-<key>`, with `-<the run's name>` after the key when the step
// ran several times (ctx.save, spec.ArtifactName in the pipelines module).
// The value is that artifact's id; nothing is derived from a name the package
// chose. A file of a step that ran several times is the one of its last run.
export function packRunFiles(
  runId: string,
  artifacts: readonly Pick<Artifact, 'id' | 'name'>[]
): PackRunLinks['files'] {
  const files = new Map<string, string>()
  const prefix = `${runId}-file-`
  for (const { id, name } of artifacts) {
    if (!name.startsWith(prefix)) continue
    const rest = name.slice(prefix.length)
    const key = rest.includes('-') ? rest.slice(0, rest.indexOf('-')) : rest
    if (key) files.set(key, id)
  }
  return files
}
