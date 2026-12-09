import { exampleUseValues } from '@api/enums'
import type { Example } from '@api/types'
import { z } from 'zod'

export const USES = exampleUseValues

// The address of the gallery: what the examples are for, the package and
// the tenant the actions of the page aim at.
export const examplesSearchSchema = z.object({
  use: z.enum(USES).optional().catch(undefined),
  pack: z.string().optional().catch(undefined),
  tenant: z.string().optional().catch(undefined),
})
export type ExamplesSearch = z.infer<typeof examplesSearchSchema>

export function galleryRows<Row extends Pick<Example, 'pack' | 'use'>>(
  rows: readonly Row[],
  search: Pick<ExamplesSearch, 'pack' | 'use'>
): Row[] {
  return rows.filter(
    (row) => (!search.pack || row.pack === search.pack) && (!search.use || row.use === search.use)
  )
}
