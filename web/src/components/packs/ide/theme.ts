// The workbench follows the application's theme: VS Code's own light or
// dark default for its chrome, the Grafana palette for the surfaces the
// editor shows most (text, canvas, borders, the accent, problem colors).

import type { GrafanaTheme2 } from '@grafana/data'

type Settings = Record<string, string | number | boolean | Record<string, string>>

// themeSettings is the editor's configuration for a Grafana theme; the
// page applies it at start and again when the theme changes.
export function themeSettings(theme: GrafanaTheme2): Settings {
  const c = theme.colors
  return {
    'workbench.colorTheme': theme.isDark ? 'Default Dark Modern' : 'Default Light Modern',
    'workbench.colorCustomizations': {
      foreground: c.text.primary,
      descriptionForeground: c.text.secondary,
      focusBorder: c.primary.border,
      'editor.background': c.background.canvas,
      'editor.foreground': c.text.primary,
      'editorGutter.background': c.background.canvas,
      'editorLineNumber.foreground': c.text.secondary,
      'editor.lineHighlightBackground': c.background.secondary,
      'editorWidget.background': c.background.secondary,
      'editorError.foreground': c.error.text,
      'editorWarning.foreground': c.warning.text,
      'editorInfo.foreground': c.info.text,
      'editorGroupHeader.tabsBackground': c.background.secondary,
      'tab.activeBackground': c.background.canvas,
      'tab.activeForeground': c.text.primary,
      'tab.inactiveBackground': c.background.secondary,
      'tab.inactiveForeground': c.text.secondary,
      'tab.border': c.border.weak,
      'sideBar.background': c.background.canvas,
      'sideBar.foreground': c.text.primary,
      'sideBar.border': c.border.weak,
      'activityBar.background': c.background.secondary,
      'activityBar.foreground': c.text.primary,
      'activityBar.inactiveForeground': c.text.secondary,
      'panel.background': c.background.canvas,
      'panel.border': c.border.weak,
      'statusBar.background': c.background.secondary,
      'statusBar.foreground': c.text.primary,
      'statusBar.border': c.border.weak,
      'titleBar.activeBackground': c.background.secondary,
      'titleBar.activeForeground': c.text.primary,
      'input.background': c.background.canvas,
      'input.foreground': c.text.primary,
      'input.border': c.border.weak,
      'list.activeSelectionBackground': c.background.secondary,
      'list.hoverBackground': c.action.hover,
      'list.activeSelectionForeground': c.text.primary,
      'editorGroup.emptyBackground': c.background.canvas,
    },
    'editor.fontSize': 12,
    'editor.tabSize': 4,
    'editor.minimap.enabled': false,
    'editor.scrollBeyondLastLine': false,
    'editor.renderWhitespace': 'selection',
    'editor.formatOnSave': true,
    'editor.wordBasedSuggestions': 'off',
    'files.autoSave': 'off',
    'workbench.tips.enabled': false,
    'workbench.editor.enablePreview': false,
    // The secondary side bar opens empty and takes the editors' width.
    'workbench.secondarySideBar.defaultVisibility': 'hidden',
  }
}

export function userConfiguration(theme: GrafanaTheme2): string {
  return JSON.stringify(themeSettings(theme))
}
