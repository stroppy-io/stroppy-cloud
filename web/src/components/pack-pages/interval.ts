// Locate a half-open interval on a sorted, nonoverlapping numeric axis.
export function intervalAt<T extends { start: number; end: number }>(
  items: readonly T[],
  x: number
): T | undefined {
  if (!Number.isFinite(x)) return
  let lo = 0,
    hi = items.length
  while (lo < hi) {
    const mid = lo + Math.floor((hi - lo) / 2),
      item = items[mid]
    if (x < item.start) hi = mid
    else if (x >= item.end) lo = mid + 1
    else return item
  }
}
