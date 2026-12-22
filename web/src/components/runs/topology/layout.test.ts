import lakehouse from '@api/mock/stands/lakehouse.json'
import patroni from '@api/mock/stands/patroni.json'
import type { RunOverview } from '@api/types'
import Elk from 'elkjs/lib/elk.bundled.js'
import { describe, expect, it } from 'vitest'
import { layoutTopology, type TopologyLayout } from './layout'
import { AGENT, topologyModel } from './model'

const overview: RunOverview = {
  run_id: 'r1',
  status: 'running',
  phase: 'workload',
  source: 'live',
  observed_at: '2026-12-22T00:00:00Z',
  phases: [],
  components: [],
  machines: [],
}

const lay = (plan: typeof patroni | typeof lakehouse, open: string[]) =>
  layoutTopology(new Elk(), topologyModel(plan, overview), new Set(open), (c) => c.key)

const cardsIn = (layout: TopologyLayout, frame: string) =>
  layout.nodes.filter((n) => n.type === 'card' && n.parentId === `f:${frame}`)

const overlap = (cards: TopologyLayout['nodes']) =>
  cards.some((a, i) =>
    cards
      .slice(i + 1)
      .some(
        (b) =>
          a.position.x < b.position.x + (b.width ?? 0) &&
          b.position.x < a.position.x + (a.width ?? 0) &&
          a.position.y < b.position.y + (b.height ?? 0) &&
          b.position.y < a.position.y + (a.height ?? 0)
      )
  )

describe('layoutTopology', () => {
  it.each([
    ['patroni, every machine', patroni, ['db', 'quorum'], 8],
    ['patroni, folded', patroni, [], 4],
    ['lakehouse, every machine', lakehouse, ['storage', 'engine'], 8],
    ['lakehouse, folded', lakehouse, [], 3],
  ])(
    '%s: whole, inside its frames and with no card over another',
    async (_, plan, open, frames) => {
      const layout = await lay(plan, open)
      const drawn = layout.nodes.filter((n) => n.type === 'frame')
      expect(drawn).toHaveLength(frames)
      expect(overlap(drawn)).toBe(false)
      for (const frame of drawn) {
        const cards = cardsIn(layout, frame.id.slice(2))
        expect(overlap(cards)).toBe(false)
        for (const card of cards) {
          expect(card.position.x + (card.width ?? 0)).toBeLessThanOrEqual(frame.width ?? 0)
          expect(card.position.y + (card.height ?? 0)).toBeLessThanOrEqual(frame.height ?? 0)
        }
        expect(cards.some((c) => c.id === `c:${AGENT}@${frame.id.slice(2)}`)).toBe(true)
      }
    }
  )

  it('ends every line on something that is drawn', async () => {
    for (const layout of [await lay(patroni, ['db']), await lay(lakehouse, ['storage'])]) {
      const ids = new Set(layout.nodes.map((n) => n.id))
      expect(layout.edges.filter((e) => !ids.has(e.source) || !ids.has(e.target))).toEqual([])
      expect(new Set(layout.edges.map((e) => e.id)).size).toBe(layout.edges.length)
    }
  })

  it('takes the metrics of every source to the agent and on to Graphene', async () => {
    const { edges } = await lay(patroni, ['db', 'quorum'])
    const from = edges.filter((e) => e.data?.kind === 'metrics').map((e) => e.source)
    for (const key of ['patroni', 'postgres_exporter', 'node-exporter'])
      expect(from).toContain(`c:${key}@db-1`)
    expect(from).toContain('c:runner@runner')
    expect(edges.find((e) => e.source === `c:${AGENT}@db-1`)?.target).toBe('s:1')
  })

  it('joins a cluster in one named bus', async () => {
    const { nodes } = await lay(patroni, ['db', 'quorum'])
    const buses = nodes.flatMap((n) => (n.type === 'bus' ? [n.data.text] : []))
    expect(buses).toContain('raft :2380')
    expect(buses).toContain('replication :5432')
  })
})
