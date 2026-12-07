// IdeIcon draws a vendored icon (icons.ts) in the theme's variant; FileIcon
// draws a package file's icon, a test file with IntelliJ's test mark.

import { css, cx } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { useStyles2, useTheme2 } from '@grafana/ui'
import { fileIcon, type IconName, iconUrl, isTestFile } from './icons'

interface IdeIconProps {
  name: IconName
  // 16 for lists and toolbars, 20 for the tool window stripes.
  size?: 16 | 20
  className?: string
}

export function IdeIcon({ name, size = 16, className }: IdeIconProps) {
  const theme = useTheme2()
  const styles = useStyles2(getStyles)
  return (
    <img
      src={iconUrl(name, theme.isDark)}
      alt=""
      aria-hidden
      className={cx(size === 20 ? styles.large : styles.small, className)}
    />
  )
}

// FileIcon is a package file's icon; a *_test.star carries the green test
// mark IntelliJ sets on test sources, at the corner of the file's icon —
// not an icon of its own, which read as an error mark.
export function FileIcon({ path, size = 16 }: { path: string; size?: 16 | 20 }) {
  const theme = useTheme2()
  const styles = useStyles2(getStyles)
  return (
    <span className={cx(size === 20 ? styles.large : styles.small, styles.file)}>
      <img
        src={iconUrl(fileIcon(path), theme.isDark)}
        alt=""
        aria-hidden
        className={styles.picture}
      />
      {isTestFile(path) && (
        <img
          src={iconUrl('run-testPassed', theme.isDark)}
          alt=""
          aria-hidden
          className={styles.mark}
        />
      )}
    </span>
  )
}

const getStyles = (theme: GrafanaTheme2) => ({
  small: css({ width: theme.spacing(2), height: theme.spacing(2), flexShrink: 0 }),
  large: css({ width: theme.spacing(2.5), height: theme.spacing(2.5), flexShrink: 0 }),
  file: css({ position: 'relative', display: 'inline-block' }),
  picture: css({ width: '100%', height: '100%', display: 'block' }),
  mark: css({ position: 'absolute', right: 0, bottom: 0, width: '60%', height: '60%' }),
})
