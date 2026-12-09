import { databaseKindValues, exampleUseValues } from '@api/enums'
import type { Example } from '@api/types'
import { z } from 'zod'

export const USES = exampleUseValues

// The address of the gallery: what the examples are for, the engine, and
// the tenant the actions of the page aim at.
export const examplesSearchSchema = z.object({
  use: z.enum(USES).optional().catch(undefined),
  db: z.enum(databaseKindValues).optional().catch(undefined),
  tenant: z.string().optional().catch(undefined),
})
export type ExamplesSearch = z.infer<typeof examplesSearchSchema>

export function galleryRows<Row extends Pick<Example, 'db_kind' | 'use'>>(
  rows: readonly Row[],
  search: Pick<ExamplesSearch, 'db' | 'use'>
): Row[] {
  return rows.filter(
    (row) => (!search.db || row.db_kind === search.db) && (!search.use || row.use === search.use)
  )
}
