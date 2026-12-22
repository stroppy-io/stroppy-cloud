import type { Component, TopologyModel } from './model'

// Hues that read on the canvas in both themes (3:1 and more) and are told from the greens, ambers and
// reds of the states.
const DARK = [
  '#6e9fff',
  '#ff9e5e',
  '#b98cff',
  '#3fc6d8',
  '#f27fb8',
  '#c9a27a',
  '#8f9bff',
  '#5ab0a5',
]
const LIGHT = [
  '#2a62d9',
  '#b8501a',
  '#7a45d6',
  '#0b7488',
  '#b0327a',
  '#85562a',
  '#4c56c9',
  '#1f7361',
]

/** The image without its registry, tag and digest: what makes two containers the same software. */
export function softwareOf(image: string): string {
  const name =
    image
      .replace(/@sha256:.*$/, '')
      .split('/')
      .pop() ?? image
  return name.replace(/:[^:]*$/, '')
}

const alike = (name: string) => name.toLowerCase().replaceAll('_', '-')

/** The image as a card shows it: the tag alone when the image is named as the component is. */
export function imageText(component: Component): string {
  if (!component.image) return ''
  const software = softwareOf(component.image)
  const tag = component.image
    .replace(/@sha256:.*$/, '')
    .split('/')
    .pop()
    ?.split(':')[1]
  if (!tag) return software
  return alike(software) === alike(component.key) ? tag : `${software}:${tag}`
}

/**
 * A colour per component. Nothing here knows a product: the same image is the same colour, colours
 * go out in the order the requests reach the components from the load, an exporter takes the colour of
 * what it watches.
 */
export function coloursOf(model: TopologyModel, dark: boolean): Map<string, string> {
  const hues = dark ? DARK : LIGHT
  const order = new Set(model.components.filter((c) => c.load).map((c) => c.key))
  // A set is walked with what is added on the way.
  for (const key of order) for (const l of model.links) if (l.from === key) order.add(l.to)
  for (const c of model.components) order.add(c.key)

  const byKey = new Map(model.components.map((c) => [c.key, c] as const))
  const hueOf = new Map<string, string>()
  const out = new Map<string, string>()
  for (const key of order) {
    const image = byKey.get(key)?.image
    const software = image ? softwareOf(image) : key
    const hue = hueOf.get(software) ?? hues[hueOf.size % hues.length]
    hueOf.set(software, hue)
    out.set(key, hue)
    const exporter = model.exporters.get(key)
    if (exporter) out.set(exporter.key, hue)
  }
  return out
}
