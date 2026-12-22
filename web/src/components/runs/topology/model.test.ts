import lakehouse from '@api/mock/stands/lakehouse.json'
import patroni from '@api/mock/stands/patroni.json'
import type { RunOverview, Schemas } from '@api/types'
import { describe, expect, it } from 'vitest'
import { AGENT, statesOf, topologyModel, worstOf } from './model'
import { coloursOf, imageText, softwareOf } from './software'

const machine = (name: string, role: string): RunOverview['machines'][number] => ({
  name,
  role,
  status: 'ready',
  presence: 'online',
})

const overviewOf = (over: Partial<RunOverview> = {}): RunOverview => ({
  run_id: 'r1',
  status: 'running',
  phase: 'workload',
  source: 'live',
  observed_at: '2026-12-22T00:00:00Z',
  phases: [{ id: 'workload', title: '', status: 'running', steps: [] }],
  components: [],
  machines: [],
  ...over,
})

describe('topologyModel', () => {
  const model = topologyModel(patroni, overviewOf())

  it('draws every component, the process inside a container and the load among them', () => {
    expect(model.components.map((c) => c.key)).toEqual([
      'runner',
      'etcd',
      'postgres',
      'patroni',
      'haproxy',
    ])
    expect(model.components.find((c) => c.key === 'patroni')?.within).toBe('postgres')
    expect(model.components[0]?.load).toBe(true)
  })

  it('sets an exporter beside what it watches and takes its link off', () => {
    expect(model.exporters.get('postgres')?.key).toBe('postgres_exporter')
    expect(model.links.some((l) => l.from === 'postgres_exporter')).toBe(false)
  })

  it('keeps the manager of a server among the components: others talk to it', () => {
    expect(model.links.filter((l) => l.from === 'patroni').map((l) => l.to)).toEqual([
      'postgres',
      'etcd',
    ])
  })

  it("tells the platform's own containers apart", () => {
    expect(model.platform.map((c) => c.key)).toEqual(['node-exporter'])
  })

  it('reads a run without a plan from what it deployed', () => {
    const old = topologyModel(
      undefined,
      overviewOf({
        machines: [machine('db-10', 'db'), machine('db-2', 'db')],
        components: [
          {
            id: 'r1-db-2-postgres',
            role: 'db',
            engine: 'postgres',
            machine: 'db-2',
            status: 'ready',
            endpoints: [],
          },
          {
            id: 'r1-db-10-postgres',
            role: 'db',
            engine: 'postgres',
            machine: 'db-10',
            status: 'ready',
            endpoints: [],
          },
        ],
      })
    )
    expect(old.roles).toMatchObject([{ key: 'db', machines: ['db-2', 'db-10'] }])
    expect(old.components).toMatchObject([{ key: 'postgres', machines: ['db-2', 'db-10'] }])
  })
})

describe('statesOf', () => {
  const model = topologyModel(patroni, overviewOf())
  const machines = [
    machine('db-1', 'db'),
    { ...machine('db-2', 'db'), presence: 'offline' as const },
  ]
  const tree: Schemas['ResourceTree'] = {
    ref: 'run/r1',
    kind: 'run',
    children: [
      { ref: 'a', kind: 'agent', phase: 'ready', labels: { machine: 'db-1' } },
      {
        ref: 'b',
        kind: 'docker',
        phase: 'failed',
        labels: { machine: 'db-1', service: 'postgres' },
      },
    ],
  }
  const state = statesOf(model, overviewOf({ machines }), tree, true)

  it.each([
    ['a container by its record', 'db-1', 'postgres', 'failed'],
    ['a process by the container that runs it', 'db-1', 'patroni', 'failed'],
    ['the agent by its own record', 'db-1', AGENT, 'ready'],
    ['what has no record yet waits', 'db-1', 'postgres_exporter', 'pending'],
    ['a silent machine says nothing of what it runs', 'db-2', 'postgres', 'offline'],
    ['the load by the phase of the run', 'runner-1', 'runner', 'ready'],
    ['a machine not created yet', 'db-3', undefined, 'pending'],
  ])('%s', (_, on, key, want) => {
    expect(state(on, key)).toBe(want)
  })

  it('has everything removed once the stand is gone', () => {
    expect(statesOf(model, overviewOf({ machines }), tree, false)('db-1', 'postgres')).toBe(
      'deleted'
    )
  })

  it('names the worst of several', () => {
    expect(worstOf(['ready', 'creating', 'failed'])).toBe('failed')
    expect(worstOf(['ready', 'ready'])).toBe('ready')
  })
})

describe('coloursOf', () => {
  it('gives one software one colour and an exporter that of what it watches', () => {
    const model = topologyModel(patroni, overviewOf())
    const colours = coloursOf(model, true)
    expect(colours.get('patroni')).toBe(colours.get('postgres'))
    expect(colours.get('postgres_exporter')).toBe(colours.get('postgres'))
    expect(new Set(['runner', 'haproxy', 'postgres', 'etcd'].map((k) => colours.get(k))).size).toBe(
      4
    )
  })

  it('colours every component of a wide stand', () => {
    const model = topologyModel(lakehouse, overviewOf())
    const colours = coloursOf(model, false)
    for (const c of model.components) expect(colours.get(c.key)).toMatch(/^#/)
  })

  it.each([
    ['registry.stroppy.io/stroppy-io/patroni:pg17-4.1.5@sha256:38', 'patroni'],
    ['localhost:5000/haproxy', 'haproxy'],
    ['postgres:17', 'postgres'],
  ])('%s', (image, want) => {
    expect(softwareOf(image)).toBe(want)
  })
})

describe('imageText', () => {
  it.each([
    [
      'the tag alone when the image is named as the component',
      'node-exporter',
      'r.io/node-exporter:v1@sha256:a',
      'v1',
    ],
    ['the name too when it is another', 'postgres', 'r.io/patroni:pg17', 'patroni:pg17'],
    ['the name without a tag', 'x', 'localhost:5000/haproxy', 'haproxy'],
  ])('%s', (_, key, image, want) => {
    expect(imageText({ key, image, machines: [], ports: [] })).toBe(want)
  })
})
