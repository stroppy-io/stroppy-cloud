import type { Schemas } from '@api/types'

type Widget = Schemas['PackWidget']
type Cells = ReadonlyMap<string, Widget>
type Page = Schemas['PackRenderPage']

// The registry resolves pages.row before publication. An explicit row names
// each column; the default grid keeps a measure's value beside its series.
export function packRowCells(row: Widget | undefined): Cells {
  const cells = new Map<string, Widget>()
  if (!row) return cells
  if (row.kind === 'row') {
    for (const child of row.children ?? []) {
      const column = child.params?.column
      if (typeof column === 'string' && column !== '') cells.set(column, child)
    }
  } else if (row.kind !== 'grid' || row.children?.length) {
    cells.set('result', row)
  }
  return cells
}

// Only column keys are shared across runs. Keep each package's declaration
// order, appending columns not seen in the preceding visible rows.
export function packRowColumns(rows: readonly Cells[]): string[] {
  const keys = new Set<string>()
  for (const cells of rows) {
    for (const column of cells.keys()) keys.add(column)
  }
  return [...keys]
}

export interface PackRows {
  // The surface of each pinned test, by test address.
  pages: ReadonlyMap<string, Page>
  // What each run brings to its page, by run id.
  runs: ReadonlyMap<string, Schemas['PackRenderedRun']>
}

export const noPackRows: PackRows = { pages: new Map(), runs: new Map() }

// PackRenderSetRequest.runs accepts at most 100 ids per request.
const renderBatchSize = 100

export function packRowBatches(ids: readonly string[]): string[][] {
  return Array.from({ length: Math.ceil(ids.length / renderBatchSize) }, (_, i) =>
    ids.slice(i * renderBatchSize, (i + 1) * renderBatchSize)
  )
}

export function packRowsOf(...sets: readonly (Schemas['PackRenderedSet'] | undefined)[]): PackRows {
  return {
    pages: new Map(sets.flatMap((set) => Object.entries(set?.pages ?? {}))),
    runs: new Map(sets.flatMap((set) => Object.entries(set?.runs ?? {}))),
  }
}

// The columns of the list, in the order the packages declare them.
export function packRowKeys(rows: PackRows): string[] {
  return packRowColumns([...rows.pages.values()].map((page) => packRowCells(page.widget)))
}

export function packRunColumnKeys(rows: PackRows, runId: string): string[] {
  const rendered = rows.runs.get(runId)
  const page = rendered?.test ? rows.pages.get(rendered.test) : undefined
  return [...packRowCells(page?.widget).keys()]
}

// The column's title: the first package's text for it.
export function packRowTitle(rows: PackRows, column: string): string {
  for (const page of rows.pages.values()) {
    const title = page.texts[`columns.${column}`]
    if (title) return title
  }
  return column
}

// The server renders the surface from its own name: a cell's path in the
// page is the surface and the child's place in the row.
const SURFACE = 'row'

export interface PackCell {
  widget: Widget
  path: string
}

export function packTile(page: Page | undefined): PackCell | undefined {
  return page?.widget && { widget: page.widget, path: 'tile' }
}

// A text of a package as one of its runs shows it: the title of a measure,
// a column, a step, by its key in the package's dictionary.
export function packText(
  rows: PackRows,
  test: string | undefined,
  key: string
): string | undefined {
  return test ? rows.pages.get(test)?.texts[key] : undefined
}

// A measure's title: the first package's text for it.
export function packMeasureTitle(rows: PackRows, measure: string): string {
  for (const page of rows.pages.values()) {
    const title = page.texts[`measures.${measure}`]
    if (title) return title
  }
  return measure
}

// The test's key in its address, owner/name@vN/version/key: what the
// package's words name it by.
export function packTestKey(test: string): string {
  return test.slice(test.lastIndexOf('/') + 1)
}

// The widget a test's page puts in a column of the run table, at its path
// in the page; none when the page has no cell there.
export function packCell(page: Page | undefined, column: string): PackCell | undefined {
  const root = page?.widget
  if (!root) return
  if (root.kind !== 'row') {
    // A single widget is the result cell, unless it is an empty grid.
    if (column !== 'result' || (root.kind === 'grid' && !root.children?.length)) return
    return { widget: root, path: SURFACE }
  }

  const children = root.children ?? []
  const index = children.findIndex((child) => child.params?.column === column)
  const widget = children[index]
  return widget && { widget, path: `${SURFACE}/${index}` }
}

// The measures a column's `stat` cells show: the list sorts by them.
export function packColumnMeasures(rows: PackRows, column: string): string[] {
  const measures = new Set<string>()
  for (const page of rows.pages.values()) {
    const cell = packCell(page, column)
    if (cell) measuresOf(cell.widget, measures)
  }
  return [...measures]
}

function measuresOf(widget: Widget, into: Set<string>) {
  for (const source of widget.sources ?? []) {
    if (source.kind === 'measure_value' && source.measure) into.add(source.measure)
  }
  for (const child of widget.children ?? []) measuresOf(child, into)
}
