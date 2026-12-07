import type { MatrixWrite } from '@api/queries/presets'

// The matrices whose name, description or axes carry the query, in any
// letter case; an empty query keeps all.
export function filterMatrices<T extends MatrixWrite>(
  matrices: readonly T[],
  q: string | undefined,
  axes: (matrix: T) => string
): T[] {
  const needle = q?.trim().toLowerCase()
  if (!needle) return [...matrices]
  return matrices.filter((matrix) =>
    `${matrix.name} ${matrix.description ?? ''} ${axes(matrix)}`.toLowerCase().includes(needle)
  )
}
