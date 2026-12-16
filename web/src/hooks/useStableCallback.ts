import { useCallback, useRef } from 'react'

// One function for the life of a component that always calls what the latest
// render passed in. Memoised table columns take a row's actions through it:
// the actions close over this render's mutation state, the columns stay put.
export function useStableCallback<A extends readonly unknown[], R>(
  fn: (...args: A) => R
): (...args: A) => R {
  const latest = useRef(fn)
  // Set while rendering, before the children: a cell drawn in this render
  // already reads this render's state (a pending mutation greys its action).
  latest.current = fn
  return useCallback((...args: A) => latest.current(...args), [])
}
