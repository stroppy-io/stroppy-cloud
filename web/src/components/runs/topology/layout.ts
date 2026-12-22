import { type Edge, type Node, Position } from '@xyflow/react'
import type { ELK, ElkNode } from 'elkjs/lib/elk-api'
import { AGENT, type Component, type Link, type Role, type TopologyModel } from './model'
import { imageText } from './software'

// Where everything stands. ELK places the machines, the components in them and the links between the
// components; the rest is measured from its answer: exporters under what they watch, the platform's
// containers and the agent at the foot of a machine, the way of the metrics, our servers below.

export type Point = { x: number; y: number }

/** A frame is one machine, or a whole role while it is folded. */
export type FrameData = { role: Role; machines: string[]; title: string; open: boolean }
export type CardData = {
  component: Component
  machines: string[]
  role: Role
  open: boolean
  ports: number[]
  exporter?: boolean
  platform?: boolean
}
export type BusData = { text: string; keys: string[]; to: string }
export type ServerData = { title: string }

export type TopoNode =
  | Node<FrameData, 'frame'>
  | Node<CardData, 'card'>
  | Node<BusData, 'bus'>
  | Node<ServerData, 'server'>
  | Node<Record<string, never>, 'servers'>

/** What a line is: a link of the stand, telemetry, or our servers among themselves. */
export type LineData = {
  kind: 'link' | 'metrics' | 'telemetry' | 'servers'
  points: Point[]
  keys: string[]
  /** The component whose colour the line takes. */
  to?: string
  label?: { text: string; at: Point }
  arrowStart?: boolean
  arrowEnd?: boolean
}
export type TopoEdge = Edge<LineData, 'line'>

export interface TopologyLayout {
  nodes: TopoNode[]
  edges: TopoEdge[]
}

const PAD = 16
const GAP = 8
const CARD_H = 44
const LINE_H = 28
const CARD_W = 188
const EXPORTER_GAP = 26
const SERVERS = { cards: ['Stroppy Cloud', 'Graphene', 'Victoria Stack'], w: 176, h: 36, gap: 72 }
const SERVERS_W =
  PAD * 2 + SERVERS.cards.length * SERVERS.w + (SERVERS.cards.length - 1) * SERVERS.gap
const SERVERS_H = 92

export const cardId = (key: string, frame: string) => `c:${key}@${frame}`
export const frameId = (frame: string) => `f:${frame}`

type Card = { component: Component; machines: string[]; exporter?: Component; w: number; h: number }
type Frame = { id: string; role: Role; machines: string[]; open: boolean; cards: Card[] }
type Line = {
  id: string
  source: string
  target: string
  keys: string[]
  to: string
  text?: string
  start?: boolean
  end?: boolean
}
type Bus = { id: string; keys: string[]; text: string; to: string; role?: string; w: number }

const isBus = (id: string) => id.startsWith('b:')
const linkText = (l: Link) => l.label || l.protocol

export const portsOf = (model: TopologyModel, c: Component): number[] => {
  const dialed = model.links.flatMap((l) => (l.to === c.key && l.port ? [l.port] : []))
  return [...new Set(dialed.length ? dialed : c.ports.slice(0, 1))]
}

function framesOf(
  model: TopologyModel,
  open: ReadonlySet<string>,
  titleOf: (c: Component) => string
) {
  return model.roles.flatMap((role): Frame[] => {
    const own = model.components.filter((c) => c.machines.some((m) => role.machines.includes(m)))
    const isOpen = open.has(role.key) && role.machines.length > 1
    const groups = isOpen ? role.machines.map((m) => [m]) : [role.machines]
    return groups.map((machines) => ({
      id: isOpen ? (machines[0] ?? role.key) : role.key,
      role,
      machines,
      open: isOpen,
      cards: own.flatMap((component): Card[] => {
        const on = component.machines.filter((m) => machines.includes(m))
        if (!on.length) return []
        const exporter = model.exporters.get(component.key)
        const ports = portsOf(model, component).join(' :').length
        const text = (name: string, side: number) => 48 + name.length * 7.8 + side * 7.2
        const w = Math.max(
          CARD_W,
          component.within ? 0 : Math.min(260, 40 + imageText(component).length * 7.4),
          text(titleOf(component), ports + 1),
          exporter ? text(exporter.key, 5) : 0
        )
        const plain = component.within || (component.load && !component.image)
        return [{ component, machines: on, exporter, w, h: plain ? LINE_H : CARD_H }]
      }),
    }))
  })
}

// Links run between components. One to one is a line; with several instances on a side they all join
// one named bus. Links of one kind inside a role are one bus: a cluster talks as a whole.
function linesOf(model: TopologyModel, frames: Frame[]) {
  const lines: Line[] = []
  const buses: Bus[] = []
  const spots = (key: string) =>
    frames
      .filter((f) => f.cards.some((c) => c.component.key === key))
      .map((f) => ({ frame: f.id, role: f.role.key, id: cardId(key, f.id) }))
  const count = (key: string) => model.components.find((c) => c.key === key)?.machines.length ?? 0

  model.links.forEach((l, i) => {
    const from = spots(l.from)
    const to = spots(l.to)
    const keys = [l.from, l.to]
    const text = linkText(l)
    const add = (source: string, target: string, more: Partial<Line>) =>
      lines.push({ id: `l${i}:${source}:${target}`, source, target, keys, to: l.to, ...more })
    // One instance has nobody of its own kind to talk to.
    if (l.from === l.to && count(l.to) < 2) return
    if (l.local) {
      for (const a of from)
        for (const b of to) if (a.frame === b.frame) add(a.id, b.id, { text, end: true })
      return
    }
    const [a, b] = [from[0], to[0]]
    if (!a || !b) return
    if (from.length === 1 && to.length === 1) {
      add(a.id, b.id, { text, end: true })
      return
    }
    const role = a.role === b.role ? a.role : undefined
    const name = l.port ? `${text} :${l.port}` : text
    let bus = role ? buses.find((x) => x.role === role && x.text === name) : undefined
    if (bus) bus.keys.push(...keys)
    else {
      bus = { id: `b:${i}`, keys: [...keys], text: name, to: l.to, role, w: name.length * 6.8 + 18 }
      buses.push(bus)
    }
    const hub = bus
    if (!role) {
      for (const s of from) add(s.id, hub.id, { keys: hub.keys })
      for (const s of to) add(hub.id, s.id, { keys: hub.keys, end: true })
      return
    }
    const join = (id: string, hit: boolean) => {
      const was = lines.find((x) => x.source === id && x.target === hub.id)
      if (was) was.start ||= hit
      else add(id, hub.id, { keys: hub.keys, to: hub.to, start: hit })
    }
    for (const s of from) join(s.id, false)
    for (const s of to) join(s.id, true)
  })
  return { lines, buses }
}

const OPTIONS = {
  'elk.algorithm': 'layered',
  'elk.direction': 'RIGHT',
  'elk.hierarchyHandling': 'INCLUDE_CHILDREN',
  'elk.edgeRouting': 'ORTHOGONAL',
  'elk.json.edgeCoords': 'ROOT',
  'elk.edgeLabels.inline': 'false',
  'elk.layered.spacing.nodeNodeBetweenLayers': '16',
  'elk.layered.spacing.edgeNodeBetweenLayers': '12',
  'elk.layered.spacing.edgeEdgeBetweenLayers': '12',
  'elk.spacing.nodeNode': '26',
  'elk.spacing.edgeNode': '18',
  'elk.spacing.edgeEdge': '14',
  'elk.layered.nodePlacement.strategy': 'NETWORK_SIMPLEX',
  'elk.layered.considerModelOrder.strategy': 'NODES_AND_EDGES',
}

const footOf = (model: TopologyModel) => model.platform.length * (CARD_H + GAP) + LINE_H

// Wide enough for the disk's line: the count, the size and the provider's name of the type.
const headWidth = (role: Role) =>
  Math.max(
    CARD_W + PAD * 2,
    ...role.disks.map((d) => 72 + (`${d.gb}`.length + 11 + (d.type ?? '').length) * 6.2)
  )

function graphOf(model: TopologyModel, frames: Frame[], lines: Line[], buses: Bus[]): ElkNode {
  const side = (id: string, x: number, at: 'WEST' | 'EAST') => ({
    id,
    x,
    y: 12,
    width: 0,
    height: 0,
    layoutOptions: { 'elk.port.side': at },
  })
  return {
    id: 'root',
    layoutOptions: OPTIONS,
    children: [
      ...frames.map((f): ElkNode => {
        const head = f.role.disks.length ? 78 : 60
        return {
          id: frameId(f.id),
          layoutOptions: {
            'elk.padding': `[top=${head},left=${PAD},bottom=${footOf(model) + GAP + PAD},right=${PAD}]`,
            // A machine is never narrower than its own header.
            'elk.nodeSize.constraints': 'MINIMUM_SIZE',
            'elk.nodeSize.minimum': `(${headWidth(f.role)}, ${head + footOf(model) + PAD})`,
          },
          children: f.cards.map((c) => ({
            id: cardId(c.component.key, f.id),
            width: c.w,
            height: c.h,
            // The room of the exporter under its component.
            ...(c.exporter && {
              labels: [{ text: 'exporter', width: c.w, height: CARD_H + EXPORTER_GAP }],
              layoutOptions: { 'elk.nodeLabels.placement': 'OUTSIDE V_BOTTOM H_CENTER' },
            }),
          })),
        }
      }),
      ...buses.map((b) => ({
        id: b.id,
        width: b.w,
        height: 24,
        layoutOptions: { 'elk.portConstraints': 'FIXED_POS' },
        ports: [side(`${b.id}/in`, 0, 'WEST'), side(`${b.id}/out`, b.w, 'EAST')],
      })),
    ],
    edges: lines.map((l) => ({
      id: l.id,
      sources: [isBus(l.source) ? `${l.source}/out` : l.source],
      targets: [isBus(l.target) ? `${l.target}/in` : l.target],
      labels: l.text ? [{ text: l.text, width: l.text.length * 6.4 + 10, height: 18 }] : [],
    })),
  }
}

type Box = { x: number; y: number; w: number; h: number }

// Machines alike are interchangeable: they are numbered from the top down.
function placedFrames(frames: Frame[], boxes: Map<string, Box>): Map<string, Frame> {
  const alike = new Map<string, Frame[]>()
  for (const f of frames) {
    const kind = [f.role.key, ...f.cards.map((c) => c.component.key)].join('/')
    alike.set(kind, [...(alike.get(kind) ?? []), f])
  }
  const top = (f: Frame) => boxes.get(frameId(f.id))?.y ?? 0
  const out = new Map<string, Frame>()
  for (const group of alike.values())
    [...group]
      .sort((a, b) => top(a) - top(b))
      .forEach((place, n) => {
        const frame = group[n]
        if (frame) out.set(place.id, frame)
      })
  return out
}

export async function layoutTopology(
  elk: Pick<ELK, 'layout'>,
  model: TopologyModel,
  open: ReadonlySet<string>,
  titleOf: (c: Component) => string
): Promise<TopologyLayout> {
  const frames = framesOf(model, open, titleOf)
  const { lines, buses } = linesOf(model, frames)
  const out = await elk.layout(graphOf(model, frames, lines, buses))

  const boxes = new Map<string, Box>()
  for (const n of out.children ?? []) {
    const box = { x: n.x ?? 0, y: n.y ?? 0, w: n.width ?? 0, h: n.height ?? 0 }
    boxes.set(n.id, box)
    for (const c of n.children ?? [])
      boxes.set(c.id, { x: c.x ?? 0, y: c.y ?? 0, w: c.width ?? 0, h: c.height ?? 0 })
  }
  const box = (id: string): Box => boxes.get(id) ?? { x: 0, y: 0, w: 0, h: 0 }
  const placed = placedFrames(frames, boxes)
  // A place keeps its lines; the machine standing in it is named anew.
  const now = (id: string) => {
    const at = id.indexOf('@')
    return isBus(id) || at < 0 ? id : `${id.slice(0, at)}@${placed.get(id.slice(at + 1))?.id}`
  }

  const nodes: TopoNode[] = []
  const edges: TopoEdge[] = []
  const line = (id: string, source: string, target: string, data: LineData) =>
    edges.push({ id, source, target, type: 'line', zIndex: data.kind === 'link' ? 5 : 1, data })
  // The size and the ends of the lines are known before anything is drawn, so nothing waits to be
  // measured: the scheme comes whole and in its place with the first frame.
  const place = (b: Box) => ({
    position: { x: b.x, y: b.y },
    width: b.w,
    height: b.h,
    measured: { width: b.w, height: b.h },
    handles: [
      { type: 'target' as const, position: Position.Left, x: 0, y: b.h / 2 },
      { type: 'source' as const, position: Position.Right, x: b.w, y: b.h / 2 },
    ],
  })

  const width = out.width ?? 0
  const sx = width / 2 - SERVERS_W / 2
  const sy = (out.height ?? 0) + 72
  const door = { x: sx + PAD + SERVERS.w * 1.5 + SERVERS.gap, y: sy + 40 }

  for (const spot of frames) {
    const f = placed.get(spot.id) ?? spot
    const id = frameId(f.id)
    const at = box(frameId(spot.id))
    const inside = { parentId: id, extent: 'parent' as const }
    const common = { role: f.role, open: f.open }
    nodes.push({
      id,
      type: 'frame',
      ...place(at),
      data: { ...common, machines: f.machines, title: f.id },
    })

    const agent = cardId(AGENT, f.id)
    const foot = at.h - PAD - footOf(model)
    const agentY = at.y + at.h - PAD - LINE_H / 2
    const gutter = at.x + PAD - 10
    // The way of the metrics inside a machine: from every source, down the gutter, to the agent.
    const metrics = (source: string, key: string, from: Point) => {
      const lane = from.x - 10
      const turn = at.y + foot - 4
      const down =
        lane - gutter < 2
          ? [{ x: gutter, y: from.y }]
          : [
              { x: lane, y: from.y },
              { x: lane, y: turn },
              { x: gutter, y: turn },
            ]
      line(`m:${source}`, source, agent, {
        kind: 'metrics',
        keys: [key, AGENT],
        arrowEnd: true,
        points: [from, ...down, { x: gutter, y: agentY - 6 }, { x: at.x + PAD, y: agentY - 6 }],
      })
    }

    for (const c of f.cards) {
      const { key } = c.component
      const own = box(cardId(key, spot.id))
      const cid = cardId(key, f.id)
      nodes.push({
        id: cid,
        type: 'card',
        ...inside,
        ...place(own),
        data: {
          ...common,
          component: c.component,
          machines: c.machines,
          ports: portsOf(model, c.component),
        },
      })
      const left = at.x + own.x
      if (c.component.scrape || c.component.load)
        metrics(cid, key, { x: left, y: at.y + own.y + own.h - 10 })
      if (!c.exporter) continue
      const y = own.y + own.h + EXPORTER_GAP
      const eid = cardId(c.exporter.key, f.id)
      nodes.push({
        id: eid,
        type: 'card',
        ...inside,
        ...place({ ...own, y, h: CARD_H }),
        data: {
          ...common,
          component: c.exporter,
          machines: c.machines,
          ports: c.exporter.ports.slice(0, 1),
          exporter: true,
        },
      })
      const middle = left + own.w / 2
      line(`x:${eid}`, eid, cid, {
        kind: 'link',
        keys: [c.exporter.key, key],
        to: key,
        arrowEnd: true,
        points: [
          { x: middle, y: at.y + y },
          { x: middle, y: at.y + own.y + own.h },
        ],
      })
      metrics(eid, c.exporter.key, { x: left, y: at.y + y + CARD_H / 2 })
    }

    model.platform.forEach((component, n) => {
      const y = foot + n * (CARD_H + GAP)
      const pid = cardId(component.key, f.id)
      nodes.push({
        id: pid,
        type: 'card',
        ...inside,
        ...place({ x: PAD, y, w: at.w - PAD * 2, h: CARD_H }),
        data: {
          ...common,
          component,
          machines: f.machines,
          ports: component.ports,
          platform: true,
        },
      })
      metrics(pid, component.key, { x: at.x + PAD, y: at.y + y + CARD_H / 2 })
    })
    nodes.push({
      id: agent,
      type: 'card',
      ...inside,
      ...place({ x: PAD, y: at.h - PAD - LINE_H, w: at.w - PAD * 2, h: LINE_H }),
      data: {
        ...common,
        component: { key: AGENT, machines: f.machines, ports: [] },
        machines: f.machines,
        ports: [],
        platform: true,
      },
    })
    // Down along the role's column to the servers.
    const column = frames.filter((o) => o.role === f.role).map((o) => box(frameId(o.id)).x)
    const lane = Math.min(...column) - 10
    line(`t:${agent}`, agent, 's:1', {
      kind: 'telemetry',
      keys: [AGENT],
      arrowEnd: true,
      points: [
        { x: at.x + PAD, y: agentY + 6 },
        { x: lane, y: agentY + 6 },
        { x: lane, y: sy - 28 },
        { x: door.x, y: sy - 28 },
        door,
      ],
    })
  }

  for (const b of buses)
    nodes.push({
      id: b.id,
      type: 'bus',
      ...place(box(b.id)),
      data: { text: b.text, keys: b.keys, to: b.to },
    })

  lines.forEach((l, i) => {
    const drawn = out.edges?.[i]
    const section = drawn?.sections?.[0]
    if (!section) return
    const label = drawn?.labels?.[0]
    line(l.id, now(l.source), now(l.target), {
      kind: 'link',
      keys: l.keys,
      to: l.to,
      arrowStart: l.start,
      arrowEnd: l.end,
      points: [section.startPoint, ...(section.bendPoints ?? []), section.endPoint],
      label:
        l.text && label
          ? {
              text: l.text,
              at: { x: (label.x ?? 0) + (label.width ?? 0) / 2, y: (label.y ?? 0) + 9 },
            }
          : undefined,
    })
  })

  // Our own servers: where the agents call, where the telemetry is kept, who reads it.
  nodes.push({
    id: 'servers',
    type: 'servers',
    ...place({ x: sx, y: sy, w: SERVERS_W, h: SERVERS_H }),
    data: {},
  })
  SERVERS.cards.forEach((title, n) => {
    const x = PAD + n * (SERVERS.w + SERVERS.gap)
    nodes.push({
      id: `s:${n}`,
      type: 'server',
      parentId: 'servers',
      extent: 'parent',
      ...place({ x, y: 40, w: SERVERS.w, h: SERVERS.h }),
      data: { title },
    })
    if (!n) return
    const y = sy + 40 + SERVERS.h / 2
    line(`s:${n}`, `s:${n - 1}`, `s:${n}`, {
      kind: n === 1 ? 'servers' : 'telemetry',
      keys: [],
      arrowEnd: true,
      points: [
        { x: sx + x - SERVERS.gap, y },
        { x: sx + x, y },
      ],
    })
  })
  return { nodes, edges }
}
