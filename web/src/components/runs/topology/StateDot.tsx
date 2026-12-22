import { css, cx } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { useStyles2 } from '@grafana/ui'
import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'
import { type State, worstOf } from './model'

// A state is told by its shape as well as by its colour: full — works, a ring — not there yet or
// no longer, a turned square — broken.
const getStyles = (theme: GrafanaTheme2) => ({
  dot: css({
    display: 'inline-block',
    flex: 'none',
    boxSizing: 'border-box',
    width: 8,
    height: 8,
    borderRadius: theme.shape.radius.circle,
    border: `2px solid ${theme.colors.text.secondary}`,
  }),
  ready: css({ borderColor: theme.colors.success.main, background: theme.colors.success.main }),
  moving: css({ borderColor: theme.colors.warning.main }),
  failed: css({
    borderColor: theme.colors.error.main,
    background: theme.colors.error.main,
    borderRadius: 1,
    transform: 'rotate(45deg)',
  }),
  gone: css({ borderColor: theme.colors.text.disabled }),
})

export function StateDot({ states }: { states: State[] }) {
  const styles = useStyles2(getStyles)
  const { t } = useTranslation()
  const worst = worstOf(states)
  const look: Record<State, string | undefined> = {
    ready: styles.ready,
    creating: styles.moving,
    deleting: styles.moving,
    failed: styles.failed,
    offline: styles.failed,
    pending: undefined,
    deleted: styles.gone,
  }
  const text = t(`runs.topology.state.${worst}`)
  return <span role="img" aria-label={text} title={text} className={cx(styles.dot, look[worst])} />
}

/** The state in words: nothing while all is as it should be, else how many are not. */
export function stateText(t: TFunction, states: State[]): string {
  const worst = worstOf(states)
  if (worst === 'ready' || worst === 'deleted') return ''
  const word = t(`runs.topology.state.${worst}`)
  if (states.length === 1) return word
  return t('runs.topology.stateOf', {
    state: word,
    count: states.filter((s) => s === worst).length,
    total: states.length,
  })
}
