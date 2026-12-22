import { createContext, useContext } from 'react'
import type { Component, State } from './model'

// What changes under a drawn topology without moving anything: the states, the selection, the
// folded roles. The nodes read it, so a state that arrives does not lay the scheme out again.
export interface TopologyLive {
  /** The state of a component on every one of the machines; without a key, of the machines. */
  states: (machines: string[], key?: string) => State[]
  colourOf: (key: string) => string | undefined
  titleOf: (component: Component) => string
  /** The same by a key. */
  nameOf: (key: string) => string
  selected?: string
  /** A card set back while another one is selected and the two do not talk. */
  cardDimmed: (key: string) => boolean
  /** A line, or a bus, that does not touch the selected card. */
  lineDimmed: (keys: string[]) => boolean
  select: (id: string) => void
  toggleRole: (key: string) => void
}

export const TopologyContext = createContext<TopologyLive | null>(null)

export function useTopologyLive(): TopologyLive {
  const live = useContext(TopologyContext)
  if (!live) throw new Error('a topology node is drawn outside of its view')
  return live
}
