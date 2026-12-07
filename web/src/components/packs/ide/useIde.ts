import { useSyncExternalStore } from 'react'
import type { IdeController, IdeState } from './controller'

// useIde reads the editor's session; a component re-renders on its change.
export function useIde(controller: IdeController): IdeState {
  return useSyncExternalStore(controller.subscribe, controller.getState)
}
