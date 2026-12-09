import type { Run } from '@api/types'
import { Dash } from '@components/DataTable/cells'
import { type PackRows, packCell, packTile } from '@helpers/pack-rows'
import { RenderedPackPage } from './RenderedPackPage'
import type { PackRunLinks } from './run-links'

const noSelect = () => undefined
const selection = {}
const noFiles: ReadonlyMap<string, string> = new Map()

// The pinned test's row column, or its whole dashboard tile when no column is named.
export function PackRunCell({
  run,
  rows,
  column,
  slug,
}: {
  run: Pick<Run, 'id' | 'pack'>
  rows: PackRows
  column?: string
  slug: string
}) {
  const rendered = run.pack ? rows.runs.get(run.id) : undefined
  const page = rendered?.test ? rows.pages.get(rendered.test) : undefined
  const cell = column === undefined ? packTile(page) : packCell(page, column)
  if (!rendered || rendered.unavailable || !cell) return column === undefined ? null : <Dash />
  return (
    <RenderedPackPage
      page={{
        widget: cell.widget,
        frames: rendered.frames ?? [],
        checks: rendered.checks ?? [],
        texts: page?.texts ?? {},
        locals: rendered.locals,
        range: rendered.range,
      }}
      path={cell.path}
      selection={selection}
      onSelect={noSelect}
      run={linksOf(slug, run.id)}
      height={column === undefined ? 64 : 24}
      compact
    />
  )
}

function linksOf(slug: string, id: string): PackRunLinks {
  return { slug, id, files: noFiles }
}
