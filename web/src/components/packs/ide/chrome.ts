// The look shared by the editor's tool windows: IntelliJ's New UI islands
// (rounded panels on the frame's background), compact rows, the tool
// window header. One place, so every window reads as one IDE.

import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'

export const getChrome = (theme: GrafanaTheme2) => ({
  island: css({
    display: 'flex',
    flexDirection: 'column',
    minWidth: 0,
    minHeight: 0,
    overflow: 'hidden',
    background: theme.colors.background.primary,
    border: `1px solid ${theme.colors.border.weak}`,
    borderRadius: theme.shape.radius.lg,
  }),
  header: css({
    display: 'flex',
    alignItems: 'center',
    gap: theme.spacing(0.5),
    flex: '0 0 auto',
    height: theme.spacing(4),
    padding: theme.spacing(0, 0.5, 0, 1.5),
    fontSize: theme.typography.bodySmall.fontSize,
    fontWeight: theme.typography.fontWeightMedium,
    color: theme.colors.text.primary,
  }),
  grow: css({ flex: '1 1 auto', minWidth: 0 }),
  scroll: css({ flex: '1 1 auto', minHeight: 0, overflow: 'auto' }),
  row: css({
    display: 'flex',
    alignItems: 'center',
    gap: theme.spacing(0.75),
    minHeight: theme.spacing(3),
    padding: theme.spacing(0, 1),
    fontSize: theme.typography.bodySmall.fontSize,
    color: theme.colors.text.primary,
    whiteSpace: 'nowrap',
    cursor: 'default',
    userSelect: 'none',
    border: 'none',
    background: 'none',
    width: '100%',
    textAlign: 'left',
    '&:hover': { background: theme.colors.action.hover },
    '&:focus-visible': { outline: `1px solid ${theme.colors.primary.border}`, outlineOffset: -1 },
  }),
  selected: css({
    background: theme.colors.action.selected,
    '&:hover': { background: theme.colors.action.selected },
  }),
  muted: css({ color: theme.colors.text.secondary, overflow: 'hidden', textOverflow: 'ellipsis' }),
  label: css({ overflow: 'hidden', textOverflow: 'ellipsis' }),
  location: css({
    marginLeft: 'auto',
    paddingLeft: theme.spacing(1),
    color: theme.colors.text.secondary,
    fontFamily: theme.typography.fontFamilyMonospace,
  }),
  // A file's name in the colors of its draft state, as IntelliJ's VCS
  // colors: changed blue, new green.
  modified: css({ color: theme.colors.info.text }),
  added: css({ color: theme.colors.success.text }),
  empty: css({
    padding: theme.spacing(2),
    fontSize: theme.typography.bodySmall.fontSize,
    color: theme.colors.text.secondary,
  }),
  code: css({ fontFamily: theme.typography.fontFamilyMonospace }),
  list: css({ listStyle: 'none', margin: 0, padding: 0 }),
  // A row under a file's row: a problem, a match, a test.
  indented: css({ paddingLeft: theme.spacing(4) }),
})
