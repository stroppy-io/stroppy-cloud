import { runQueries } from '@api/queries/runs'
import type { Run, RunOverview, Schemas } from '@api/types'
import { ErrorState } from '@app/ErrorState'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import {
  Checkbox,
  EmptyState,
  IconButton,
  LoadingPlaceholder,
  Spinner,
  Text,
  useStyles2,
  useTheme2,
} from '@grafana/ui'
import { isTerminal } from '@helpers/run-status'
import { useRun } from '@hooks/useRun'
import { useTenant } from '@hooks/useTenant'
import { useTopic } from '@hooks/useTopic'
import { useQuery } from '@tanstack/react-query'
import {
  Background,
  BackgroundVariant,
  getViewportForBounds,
  Panel,
  ReactFlow,
  ReactFlowProvider,
  useReactFlow,
  useStoreApi,
} from '@xyflow/react'
import '@xyflow/react/dist/style.css'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ShellDrawer } from '../shell/ShellDrawer'
import { TopologyContext, type TopologyLive } from './context'
import { layoutTopology, type TopologyLayout, type TopoNode } from './layout'
import {
  AGENT,
  type Component,
  type StateOf,
  statesOf,
  type TopologyModel,
  topologyModel,
} from './model'
import { coloursOf } from './software'
import { topologyEdgeTypes } from './TopologyEdge'
import { topologyNodeTypes } from './TopologyNodes'
import { TopologyPanel } from './TopologyPanel'

const FIT = { padding: 0.03, minZoom: 0.2, maxZoom: 1.2 }
const FIT_MS = 200
// A stand of more machines opens with its roles folded.
const OPEN_UP_TO = 12

const getStyles = (theme: GrafanaTheme2) => ({
  // Fills the run page's tab body (web/AGENTS.md §18).
  tab: css({
    flex: '1 1 auto',
    minHeight: 420,
    display: 'flex',
    flexDirection: 'column',
    border: `1px solid ${theme.colors.border.weak}`,
    borderRadius: theme.shape.radius.default,
    background: theme.colors.background.canvas,
    overflow: 'hidden',
  }),
  bar: css({
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: theme.spacing(1, 3),
    padding: theme.spacing(1, 2),
    borderBottom: `1px solid ${theme.colors.border.weak}`,
  }),
  toggle: css({ display: 'flex', alignItems: 'center', gap: theme.spacing(1) }),
  wire: css({
    width: 20,
    borderTop: `2px solid ${theme.colors.success.main}`,
  }),
  body: css({ flex: 1, minHeight: 0, display: 'flex' }),
  canvas: css({ flex: 1, minWidth: 0, position: 'relative' }),
  controls: css({
    display: 'flex',
    flexDirection: 'column',
    gap: theme.spacing(0.5),
    padding: theme.spacing(0.5),
    background: theme.colors.background.primary,
    border: `1px solid ${theme.colors.border.weak}`,
    borderRadius: theme.shape.radius.default,
  }),
  center: css({
    height: '100%',
    display: 'flex',
    flexDirection: 'column',
    alignItems: 'center',
    justifyContent: 'center',
    gap: theme.spacing(1),
  }),
})

// The run, its overview and its records, pushed while the run goes; REST only starts them.
function useTopologyData(id: string) {
  const { slug } = useTenant()
  const run = useRun(slug, id).data
  const live = !!run && !isTerminal(run.status)
  const overview = useQuery(runQueries.overview(slug, id))
  useTopic<RunOverview>({
    topic: `run.overview/${id}`,
    queryKey: runQueries.overview(slug, id).queryKey,
    enabled: live,
  })
  const tree = useQuery({ ...runQueries.tree(slug, id), retry: false })
  useTopic<Schemas['ResourceTree']>({
    topic: `run.tree/${id}`,
    queryKey: runQueries.tree(slug, id).queryKey,
    enabled: live,
  })
  return { run, overview, tree: tree.data }
}

/** The layout of a model: the last one stays on screen until the next is ready. */
function useLayout(
  model: TopologyModel | undefined,
  open: ReadonlySet<string>,
  titleOf: (c: Component) => string
): TopologyLayout | undefined {
  const [layout, setLayout] = useState<TopologyLayout>()
  useEffect(() => {
    if (!model?.roles.length) return
    let live = true
    let stop = () => {}
    void import('./elk')
      .then(({ startElk }) => {
        if (!live) return undefined
        const elk = startElk()
        stop = () => elk.terminateWorker()
        return layoutTopology(elk, model, open, titleOf)
      })
      .then((next) => {
        if (live && next) setLayout(next)
        stop()
      })
    return () => {
      live = false
      stop()
    }
  }, [model, open, titleOf])
  return layout
}

function Canvas({
  layout,
  wires,
  narrowed,
}: {
  layout: TopologyLayout
  wires: boolean
  narrowed: boolean
}) {
  const styles = useStyles2(getStyles)
  const theme = useTheme2()
  const { t } = useTranslation()
  const rf = useReactFlow()
  const store = useStoreApi()
  // React Flow's own fit waits for frames and for its record of the canvas's size: the scheme would
  // flash at its full size before the first, and miss the panel that has just opened beside it.
  const fitView = useCallback(
    (duration?: number) => {
      const canvas = store.getState().domNode
      if (!canvas) return
      const { clientWidth: width, clientHeight: height } = canvas
      const bounds = rf.getNodesBounds(rf.getNodes())
      const still = window.matchMedia('(prefers-reduced-motion: reduce)').matches
      void rf.setViewport(
        getViewportForBounds(bounds, width, height, FIT.minZoom, FIT.maxZoom, FIT.padding),
        still ? undefined : { duration }
      )
    },
    [rf, store]
  )
  // The scheme opens fitted; later a new layout or the panel beside it refits what is on screen.
  const fitted = useRef({ layout, narrowed })
  useEffect(() => {
    if (fitted.current.layout === layout && fitted.current.narrowed === narrowed) return
    fitted.current = { layout, narrowed }
    fitView(FIT_MS)
  }, [layout, narrowed, fitView])
  const edges = useMemo(
    () =>
      wires
        ? layout.edges
        : layout.edges.filter(
            (e) => e.data?.kind !== 'metrics' && !e.source.includes(`:${AGENT}@`)
          ),
    [layout.edges, wires]
  )
  return (
    <ReactFlow
      nodes={layout.nodes}
      edges={edges}
      nodeTypes={topologyNodeTypes}
      edgeTypes={topologyEdgeTypes}
      onInit={() => fitView()}
      nodesDraggable={false}
      nodesConnectable={false}
      nodesFocusable={false}
      edgesFocusable={false}
      elementsSelectable={false}
      zoomOnDoubleClick={false}
      minZoom={FIT.minZoom}
      maxZoom={2}
      proOptions={{ hideAttribution: true }}
      colorMode={theme.isDark ? 'dark' : 'light'}
    >
      <Background variant={BackgroundVariant.Dots} gap={20} color={theme.colors.border.weak} />
      <Panel position="bottom-left">
        <div className={styles.controls}>
          <IconButton
            name="search-plus"
            tooltip={t('runs.topology.controls.zoomIn')}
            onClick={() => void rf.zoomIn({ duration: 200 })}
          />
          <IconButton
            name="search-minus"
            tooltip={t('runs.topology.controls.zoomOut')}
            onClick={() => void rf.zoomOut({ duration: 200 })}
          />
          <IconButton
            name="home-alt"
            tooltip={t('runs.topology.controls.fit')}
            onClick={() => fitView(FIT_MS)}
          />
        </div>
      </Panel>
    </ReactFlow>
  )
}

type Selectable = Extract<TopoNode, { type?: 'frame' | 'card' }>
const selectable = (n: TopoNode): n is Selectable => n.type === 'frame' || n.type === 'card'

function Scheme({
  run,
  overview,
  model,
  stateOf,
  gone,
}: {
  run: Run
  overview: RunOverview
  model: TopologyModel
  stateOf: StateOf
  gone: boolean
}) {
  const styles = useStyles2(getStyles)
  const theme = useTheme2()
  const { t } = useTranslation()
  const many = useMemo(
    () => model.roles.filter((r) => r.machines.length > 1).map((r) => r.key),
    [model]
  )
  const [open, setOpen] = useState<ReadonlySet<string>>(() => {
    const machines = model.roles.reduce((n, r) => n + r.machines.length, 0)
    return new Set(machines > OPEN_UP_TO ? [] : many)
  })
  const [wires, setWires] = useState(true)
  const [selected, setSelected] = useState<string>()
  const [shell, setShell] = useState<string>()

  const titleOf = useCallback((c: Component) => (c.load ? t('runs.topology.load') : c.key), [t])
  const layout = useLayout(model, open, titleOf)
  const colours = useMemo(() => coloursOf(model, theme.isDark), [model, theme.isDark])
  const node = layout?.nodes.filter(selectable).find((n) => n.id === selected)

  const live = useMemo((): TopologyLive => {
    const key = node?.type === 'card' ? node.data.component.key : undefined
    const near = new Set(key ? [key] : [])
    for (const l of model.links) {
      if (l.from === key) near.add(l.to)
      if (l.to === key) near.add(l.from)
    }
    for (const [watched, exporter] of model.exporters) {
      if (watched === key) near.add(exporter.key)
      if (exporter.key === key) near.add(watched)
    }
    const scraped = [...model.components, ...model.exporters.values(), ...model.platform]
    if (key === AGENT) for (const c of scraped) if (c.scrape || c.load) near.add(c.key)
    const byKey = new Map(model.components.map((c) => [c.key, c] as const))
    return {
      states: (machines, what) => machines.map((m) => stateOf(m, what)),
      colourOf: (k) => colours.get(k),
      titleOf,
      nameOf: (k) => {
        const c = byKey.get(k)
        return c ? titleOf(c) : k
      },
      selected,
      cardDimmed: (k) => !!key && !near.has(k),
      lineDimmed: (keys) => !!key && !keys.includes(key),
      select: (id) => setSelected((was) => (was === id ? undefined : id)),
      toggleRole: (role) => {
        setSelected(undefined)
        setOpen((was) => {
          const next = new Set(was)
          if (!next.delete(role)) next.add(role)
          return next
        })
      },
    }
  }, [node, model, stateOf, colours, titleOf, selected])

  return (
    <TopologyContext.Provider value={live}>
      <div className={styles.tab}>
        <div className={styles.bar}>
          {many.length > 0 && (
            <Checkbox
              label={t('runs.topology.everyMachine')}
              value={many.every((r) => open.has(r))}
              onChange={(e) => {
                setSelected(undefined)
                setOpen(new Set(e.currentTarget.checked ? many : []))
              }}
            />
          )}
          <span className={styles.toggle}>
            <Checkbox
              label={t('runs.topology.metricsPath')}
              value={wires}
              onChange={(e) => setWires(e.currentTarget.checked)}
            />
            <span className={styles.wire} />
          </span>
          {gone && (
            <Text variant="bodySmall" color="secondary">
              {t('runs.topology.gone')}
            </Text>
          )}
        </div>
        <div className={styles.body}>
          <div className={styles.canvas}>
            {layout ? (
              <ReactFlowProvider>
                <Canvas layout={layout} wires={wires} narrowed={!!node} />
              </ReactFlowProvider>
            ) : (
              <div className={styles.center}>
                <Spinner size="lg" />
              </div>
            )}
          </div>
          {node && (
            <TopologyPanel
              node={node}
              model={model}
              overview={overview}
              run={run}
              onShell={setShell}
              onClose={() => setSelected(undefined)}
            />
          )}
        </div>
        {shell && (
          <ShellDrawer runId={run.id} machine={shell} onClose={() => setShell(undefined)} />
        )}
      </div>
    </TopologyContext.Provider>
  )
}

export function TopologyView({ id }: { id: string }) {
  const styles = useStyles2(getStyles)
  const { t } = useTranslation()
  const { run, overview, tree } = useTopologyData(id)
  const plan = run?.pack_spec?.topology
  // A plan that names its components is the whole scheme: a push that moves only the states then
  // leaves the model, and so the layout, as it is.
  const seen = plan?.components.length ? undefined : overview.data
  const machines = seen?.machines
  const components = seen?.components
  const model = useMemo(
    () =>
      topologyModel(plan, { run_id: id, machines: machines ?? [], components: components ?? [] }),
    [plan, id, machines, components]
  )
  const gone = !!run && isTerminal(run.status) && !run.stand_kept
  const stateOf = useMemo(
    () => overview.data && statesOf(model, overview.data, tree, !gone),
    [model, overview.data, tree, gone]
  )

  if (overview.isError)
    return <ErrorState error={overview.error} onRetry={() => void overview.refetch()} compact />
  if (!overview.data || !run || !stateOf)
    return <LoadingPlaceholder text={t('common.misc.loading')} />
  if (model.roles.length)
    return <Scheme run={run} overview={overview.data} model={model} stateOf={stateOf} gone={gone} />
  return (
    <div className={styles.tab}>
      <div className={styles.center}>
        {isTerminal(run.status) ? (
          <EmptyState variant="not-found" message={t('runs.topology.empty')} hideImage>
            {t('runs.topology.emptyHint')}
          </EmptyState>
        ) : (
          <>
            <Spinner size="lg" />
            <Text color="secondary">{t('runs.topology.provisioning')}</Text>
          </>
        )}
      </div>
    </div>
  )
}
