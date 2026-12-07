import type { Run } from '@api/types'
import { Dash } from '@components/DataTable/cells'
import { type PackRows, packCell } from '@helpers/pack-rows'
import { RenderedPackPage } from './RenderedPackPage'
import type { PackRunLinks } from './run-links'

const noSelect = () => undefined
const selection = {}
const noFiles: ReadonlyMap<string, string> = new Map()

// One column of a run's row in a list: what the run's pinned test puts in
// that column of `pages.row`, drawn with the run's own data. A run without
// the cell — no package run, a page that could not be read, a column its
// test does not declare — shows a dash.
export function PackRunCell({
  run,
  rows,
  column,
  slug,
}: {
  run: Pick<Run, 'id' | 'pack'>
  rows: PackRows
  column: string
  slug: string
}) {
  const rendered = run.pack ? rows.runs.get(run.id) : undefined
  const page = rendered?.test ? rows.pages.get(rendered.test) : undefined
  const cell = packCell(page, column)
  if (!rendered || rendered.unavailable || !cell) return <Dash />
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
      height={24}
      compact
    />
  )
}

function linksOf(slug: string, id: string): PackRunLinks {
  return { slug, id, files: noFiles }
}
