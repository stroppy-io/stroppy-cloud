import type { Schemas } from '@api/types'

export type PackRatingEntry = Schemas['PackRatingEntry']

export function packRatingTables(rows: readonly PackRatingEntry[]) {
  const tables = new Map<string, PackRatingEntry[]>()
  for (const row of rows) {
    const table = tables.get(row.table_id)
    if (table) table.push(row)
    else tables.set(row.table_id, [row])
  }
  return [...tables]
}
