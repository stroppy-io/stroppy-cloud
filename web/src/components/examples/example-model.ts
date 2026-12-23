import { exampleUseValues } from '@api/enums'
import type { Example } from '@api/types'
import { z } from 'zod'

export const USES = exampleUseValues

// The address of the gallery: what the examples are for, the test and
// the tenant the actions of the page aim at.
export const examplesSearchSchema = z.object({
  use: z.enum(USES).optional().catch(undefined),
  test: z.string().optional().catch(undefined),
  tenant: z.string().optional().catch(undefined),
})
export type ExamplesSearch = z.infer<typeof examplesSearchSchema>

export function galleryRows<Row extends Pick<Example, 'test' | 'use'>>(
  rows: readonly Row[],
  search: Pick<ExamplesSearch, 'test' | 'use'>
): Row[] {
  return rows.filter(
    (row) => (!search.test || row.test === search.test) && (!search.use || row.use === search.use)
  )
}

// The examples by what they are for, in the order the contract lists the
// uses; a use without examples is left out.
export function byUse<Row extends Pick<Example, 'use'>>(
  rows: readonly Row[]
): [Example['use'], Row[]][] {
  return USES.map((use): [Example['use'], Row[]] => [
    use,
    rows.filter((row) => row.use === use),
  ]).filter(([, group]) => group.length > 0)
}
