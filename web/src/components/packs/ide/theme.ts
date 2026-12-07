// The editor's look comes from the kit's tokens: the surfaces, the text and
// the problem colors of the palette, and one series color per kind of
// token, the same in the TextMate grammar and in the server's semantic
// tokens (pipelines/pack/lsp/semantic.go Legend).

import { type Mode, tokens } from '@/kit/tokens'

type Settings = Record<string, unknown>

// syntaxColors maps each kind of token to its color.
export function syntaxColors(mode: Mode) {
  const c = tokens.color[mode]
  const s = tokens.series[mode]
  return {
    keyword: s[1] ?? c.text,
    string: c.success,
    number: s[5] ?? c.text,
    comment: c.muted,
    function: c.primaryText,
    builtin: s[3] ?? c.text,
    parameter: s[4] ?? c.text,
    type: s[6] ?? c.text,
    text: c.text,
  }
}

// themeSettings is the user configuration the editor runs with in a mode;
// the page applies it at start and again when the theme changes.
export function themeSettings(mode: Mode): Settings {
  const c = tokens.color[mode]
  const x = syntaxColors(mode)
  return {
    'workbench.colorTheme': mode === 'dark' ? 'Default Dark Modern' : 'Default Light Modern',
    'workbench.colorCustomizations': {
      focusBorder: c.primary,
      foreground: c.text,
      'editor.background': c.panel,
      'editor.foreground': c.text,
      'editorGutter.background': c.panel,
      'editorLineNumber.foreground': c.disabled,
      'editorLineNumber.activeForeground': c.text,
      'editor.lineHighlightBackground': c.raised,
      'editor.lineHighlightBorder': c.raised,
      'editorCursor.foreground': c.text,
      'editorIndentGuide.background1': c.line,
      'editorIndentGuide.activeBackground1': c.lineStrong,
      'editorWidget.background': c.raised,
      'editorWidget.border': c.line,
      'editorHoverWidget.background': c.raised,
      'editorHoverWidget.border': c.line,
      'editorSuggestWidget.background': c.raised,
      'editorSuggestWidget.border': c.line,
      'editorSuggestWidget.selectedBackground': c.panel,
      'editorSuggestWidget.highlightForeground': c.primaryText,
      'editorError.foreground': c.error,
      'editorWarning.foreground': c.warning,
      'editorInfo.foreground': c.info,
      'editorInlayHint.background': c.raised,
      'editorInlayHint.foreground': c.muted,
      'editorBracketMatch.border': c.lineStrong,
      'editorOverviewRuler.border': c.panel,
      'scrollbarSlider.background': `${c.lineStrong}80`,
      'scrollbarSlider.hoverBackground': c.lineStrong,
      'peekView.border': c.primary,
      'peekViewTitle.background': c.raised,
      'peekViewEditor.background': c.panel,
      'peekViewResult.background': c.raised,
      'input.background': c.panel,
      'input.border': c.line,
      'list.hoverBackground': c.panel,
      'list.activeSelectionBackground': c.panel,
      'quickInput.background': c.raised,
    },
    'editor.tokenColorCustomizations': {
      textMateRules: [
        { scope: 'keyword', settings: { foreground: x.keyword } },
        { scope: 'string', settings: { foreground: x.string } },
        { scope: 'constant.numeric', settings: { foreground: x.number } },
        { scope: 'constant.character.escape', settings: { foreground: x.type } },
        { scope: 'comment', settings: { foreground: x.comment, fontStyle: 'italic' } },
        { scope: 'entity.name.function', settings: { foreground: x.function } },
        { scope: 'support.function.builtin', settings: { foreground: x.builtin } },
      ],
    },
    'editor.semanticHighlighting.enabled': true,
    'editor.semanticTokenColorCustomizations': {
      enabled: true,
      rules: {
        keyword: x.keyword,
        string: x.string,
        number: x.number,
        comment: { foreground: x.comment, italic: true },
        function: x.function,
        method: x.function,
        variable: x.text,
        parameter: x.parameter,
        property: x.text,
        builtin: x.builtin,
        operator: x.text,
        type: x.type,
      },
    },
    'editor.fontFamily': tokens.font.mono,
    'editor.fontSize': 13,
    'editor.lineHeight': 20,
    'editor.tabSize': 4,
    'editor.insertSpaces': true,
    'editor.minimap.enabled': false,
    'editor.scrollBeyondLastLine': false,
    'editor.renderWhitespace': 'selection',
    'editor.wordBasedSuggestions': 'off',
    'editor.inlayHints.enabled': 'on',
    'editor.glyphMargin': true,
    'editor.stickyScroll.enabled': false,
    'editor.guides.indentation': true,
    'files.autoSave': 'off',
  }
}
