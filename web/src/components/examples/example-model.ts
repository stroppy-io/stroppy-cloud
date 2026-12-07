import { databaseKindValues, exampleUseValues } from '@api/enums'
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
