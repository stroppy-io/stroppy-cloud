// The editor's icons: JetBrains' New UI artwork (icons/NOTICE.md), each in
// a light and a dark variant, picked by the theme. They are pre-colored
// pictures, not glyphs in the theme's colors: that is what makes the
// editor look like an IntelliJ IDE.

import { isManifest } from './manifest-file'
import { SYMBOL_KIND } from './symbols'
import { baseName } from './tree'

const urls = import.meta.glob<string>('./icons/*.svg', {
  eager: true,
  query: '?url',
  import: 'default',
})

interface Variants {
  light?: string
  dark?: string
}

const ICONS = new Map<string, Variants>()
for (const [path, url] of Object.entries(urls)) {
  const base = path.slice(path.lastIndexOf('/') + 1, -'.svg'.length)
  const name = base.replace(/_dark$/, '')
  const entry = ICONS.get(name) ?? {}
  if (base.endsWith('_dark')) entry.dark = url
  else entry.light = url
  ICONS.set(name, entry)
}

export type IconName =
  | `file-${string}`
  | `node-${string}`
  | `tool-${string}`
  | `run-${string}`
  | `gutter-${string}`
  | `status-${string}`
  | `ui-${string}`
  | `act-${string}`

// iconUrl is an icon's picture for a theme; an unknown name is a bug the
// tests catch (icons.test.ts), drawn as the unknown file type.
export function iconUrl(name: IconName, dark: boolean): string {
  const variants = ICONS.get(name) ?? ICONS.get('file-unknown')
  return (dark ? variants?.dark : variants?.light) ?? ''
}

// hasIcon tells whether the set has an icon in both themes.
export function hasIcon(name: string): boolean {
  const variants = ICONS.get(name)
  return variants?.light !== undefined && variants.dark !== undefined
}

const BY_EXTENSION: Record<string, IconName> = {
  json: 'file-json',
  md: 'file-markdown',
  txt: 'file-text',
  sql: 'file-sql',
  yaml: 'file-yaml',
  yml: 'file-yaml',
  csv: 'file-csv',
  sh: 'file-shell',
  toml: 'file-toml',
  html: 'file-html',
  js: 'file-javaScript',
  ts: 'file-typeScript',
  py: 'file-text',
  png: 'file-image',
  jpg: 'file-image',
  jpeg: 'file-image',
  svg: 'file-image',
  gif: 'file-image',
}

// fileIcon is a package file's icon: pack.star or test.star is the manifest, a
// *_test.star the test (the Starlark file's icon, with the test mark
// FileIcon draws at its corner), the rest of the Starlark is Bazel's
// (Starlark is Bazel's language), a locale is i18n.
export function fileIcon(path: string): IconName {
  const name = baseName(path)
  if (isManifest(path)) return 'file-manifest'
  if (name.endsWith('.star')) return 'file-bazel'
  if (/(^|\/)locales\/[^/]+\.json$/.test(path)) return 'file-i18n'
  const dot = name.lastIndexOf('.')
  if (dot < 0) return 'file-text'
  return BY_EXTENSION[name.slice(dot + 1).toLowerCase()] ?? 'file-unknown'
}

// symbolIcon is a symbol's icon by its protocol kind.
// isTestFile tells whether a path is a package's test file.
export function isTestFile(path: string): boolean {
  return baseName(path).endsWith('_test.star')
}

export function symbolIcon(kind: number): IconName {
  switch (kind) {
    case SYMBOL_KIND.function:
      return 'node-function'
    case SYMBOL_KIND.method:
      return 'node-method'
    case SYMBOL_KIND.constant:
      return 'node-constant'
    case SYMBOL_KIND.class:
    case SYMBOL_KIND.object:
      return 'node-class'
    case SYMBOL_KIND.property:
    case SYMBOL_KIND.key:
      return 'node-property'
    case SYMBOL_KIND.field:
      return 'node-field'
    case SYMBOL_KIND.module:
      return 'node-module'
    default:
      return 'node-variable'
  }
}
