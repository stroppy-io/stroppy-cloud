// Column widths for a measured table. A share (`"28%"`) of the room the fixed
// columns leave is held between the column's `minWidth` and `maxWidth`; once
// the shares reach their ceilings the table stops growing and the rest of the
// row stays empty at its end, instead of widening the gaps between columns.
export interface FitColumn {
  width?: number | string
  minWidth?: number
  maxWidth?: number
}

export interface Fit {
  widths: (number | string | undefined)[]
  // The table's own width when every column got pixels; otherwise it fills its box.
  table?: number
}

const share = (width: number | string | undefined) =>
  typeof width === 'string' && width.endsWith('%') ? Number.parseFloat(width) : undefined

export function fitColumns(columns: FitColumn[], fixed: number, box: number): Fit {
  if (box <= 0 || !columns.some((c) => c.maxWidth !== undefined))
    return { widths: columns.map((c) => c.width) }
  const room =
    box - fixed - columns.reduce((sum, c) => sum + (typeof c.width === 'number' ? c.width : 0), 0)
  // A column held at its bound leaves the rest of the room to the others, by
  // their shares; each pass pins at least one column, so it ends.
  const pinned = new Map<number, number>()
  for (;;) {
    const free = columns.flatMap((c, i) => {
      const pct = share(c.width)
      return pct === undefined || pinned.has(i) ? [] : [{ c, i, pct }]
    })
    const left = room - [...pinned.values()].reduce((sum, w) => sum + w, 0)
    const total = free.reduce((sum, f) => sum + f.pct, 0)
    const bound = free.find(({ c, pct }) => {
      const w = (left * pct) / total
      return w < (c.minWidth ?? 0) || w > (c.maxWidth ?? Number.POSITIVE_INFINITY)
    })
    if (!bound) {
      for (const { i, pct } of free) pinned.set(i, (left * pct) / total)
      break
    }
    const w = (left * bound.pct) / total
    pinned.set(
      bound.i,
      w < (bound.c.minWidth ?? 0) ? (bound.c.minWidth ?? 0) : (bound.c.maxWidth ?? w)
    )
  }
  const widths = columns.map((c, i) => {
    const w = pinned.get(i)
    return w === undefined ? c.width : Math.floor(w)
  })
  if (!widths.every((w) => typeof w === 'number')) return { widths }
  return {
    widths,
    table: fixed + widths.reduce<number>((sum, w) => sum + (typeof w === 'number' ? w : 0), 0),
  }
}
