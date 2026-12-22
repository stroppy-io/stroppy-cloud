import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { useStyles2, useTheme2 } from '@grafana/ui'
import { BaseEdge, EdgeLabelRenderer, type EdgeProps } from '@xyflow/react'
import { memo } from 'react'
import { useTopologyLive } from './context'
import type { Point, TopoEdge } from './layout'
import { pathThrough } from './path'

const getStyles = (theme: GrafanaTheme2) => ({
  label: css({
    position: 'absolute',
    pointerEvents: 'none',
    whiteSpace: 'nowrap',
    fontSize: theme.typography.bodySmall.fontSize,
    lineHeight: '16px',
    color: theme.colors.text.secondary,
  }),
})

// The end of a line, drawn as a path of its own: a marker would need one definition per colour.
function Arrow({ from, to, colour }: { from: Point; to: Point; colour: string }) {
  const turn = (Math.atan2(to.y - from.y, to.x - from.x) * 180) / Math.PI
  return (
    <path
      d="M0,0 L-7,-3.5 L-7,3.5 Z"
      fill={colour}
      transform={`translate(${to.x},${to.y}) rotate(${turn})`}
    />
  )
}

export const LineEdge = memo(function LineEdge({ data }: EdgeProps<TopoEdge>) {
  const styles = useStyles2(getStyles)
  const theme = useTheme2()
  const live = useTopologyLive()
  if (!data) return null
  const { points, kind, keys, label } = data
  const quiet = theme.colors.text.secondary
  const telemetry = kind === 'metrics' || kind === 'telemetry'
  const colour = telemetry
    ? theme.colors.success.main
    : ((data.to && live.colourOf(data.to)) ?? quiet)
  const opacity = keys.length > 0 && live.lineDimmed(keys) ? 0.15 : telemetry ? 0.75 : 1
  const [a, b] = points
  const [y, z] = points.slice(-2)
  return (
    <>
      <g opacity={opacity}>
        <BaseEdge
          path={pathThrough(points)}
          style={{
            stroke: colour,
            strokeWidth: telemetry ? 1 : 1.5,
            strokeDasharray: kind === 'telemetry' ? '4 4' : undefined,
          }}
        />
        {data.arrowEnd && y && z && <Arrow from={y} to={z} colour={colour} />}
        {data.arrowStart && a && b && <Arrow from={b} to={a} colour={colour} />}
      </g>
      {label && (
        <EdgeLabelRenderer>
          <div
            className={styles.label}
            style={{
              opacity,
              transform: `translate(-50%, -50%) translate(${label.at.x}px, ${label.at.y}px)`,
            }}
          >
            {label.text}
          </div>
        </EdgeLabelRenderer>
      )}
    </>
  )
})

export const topologyEdgeTypes = { line: LineEdge }
