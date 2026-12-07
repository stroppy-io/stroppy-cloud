// The Structure tool window: the active file's symbols from the language
// server, nested; a click puts the cursor on the symbol.

import { css, cx } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { useStyles2 } from '@grafana/ui'
import { useTranslation } from 'react-i18next'
import { getChrome } from './chrome'
import type { IdeController } from './controller'
import { IdeIcon } from './IdeIcon'
import { symbolIcon } from './icons'
import { type Outline, pathAt } from './symbols'
import { useIde } from './useIde'

export function StructureView({ controller }: { controller: IdeController }) {
  const { t } = useTranslation()
  const state = useIde(controller)
  const chrome = useStyles2(getChrome)
  const styles = useStyles2(getStyles)
  const path = controller.activePath()
  const current = new Set(pathAt(state.outline, (state.cursor?.line ?? 0) - 1))

  const renderSymbol = (symbol: Outline, depth: number) => (
    <li key={`${symbol.name}:${symbol.line}`}>
      <button
        type="button"
        className={cx(chrome.row, current.has(symbol) && chrome.selected)}
        style={{ paddingLeft: `calc(${depth} * var(--ide-indent) + var(--ide-pad))` }}
        onClick={() => {
          if (path)
            void controller.open(path, { line: symbol.line + 1, column: symbol.character + 1 })
        }}
      >
        <IdeIcon name={symbolIcon(symbol.kind)} />
        <span className={chrome.label}>{symbol.name}</span>
        {symbol.detail && <span className={chrome.muted}>{symbol.detail}</span>}
      </button>
      {symbol.children.length > 0 && (
        <ul className={styles.list}>
          {symbol.children.map((child) => renderSymbol(child, depth + 1))}
        </ul>
      )}
    </li>
  )

  return (
    <section className={chrome.island} aria-label={t('packs.ide.structure.title')}>
      <div className={chrome.header}>
        <span className={chrome.grow}>{t('packs.ide.structure.title')}</span>
      </div>
      <div className={cx(chrome.scroll, styles.tree)}>
        {state.outline.length === 0 ? (
          <div className={chrome.empty}>
            {state.lsp === 'open'
              ? t('packs.ide.structure.empty')
              : t('packs.ide.structure.noServer')}
          </div>
        ) : (
          <ul className={styles.list}>{state.outline.map((symbol) => renderSymbol(symbol, 0))}</ul>
        )}
      </div>
    </section>
  )
}

const getStyles = (theme: GrafanaTheme2) => ({
  tree: css({ '--ide-indent': theme.spacing(2), '--ide-pad': theme.spacing(1) }),
  list: css({ listStyle: 'none', margin: 0, padding: 0 }),
})
