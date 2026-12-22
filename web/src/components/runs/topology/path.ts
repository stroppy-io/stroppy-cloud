import type { Point } from './layout'

const RADIUS = 6

/** A path through the points with its corners rounded. */
export function pathThrough(points: Point[]): string {
  return points
    .map((p, i) => {
      const before = points[i - 1]
      const after = points[i + 1]
      if (!before) return `M${p.x},${p.y}`
      if (!after) return `L${p.x},${p.y}`
      const towards = (q: Point) => {
        const far = Math.hypot(q.x - p.x, q.y - p.y) || 1
        const r = Math.min(RADIUS, far / 2) / far
        return `${p.x + (q.x - p.x) * r},${p.y + (q.y - p.y) * r}`
      }
      return `L${towards(before)} Q${p.x},${p.y} ${towards(after)}`
    })
    .join(' ')
}
