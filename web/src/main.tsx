import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { keepStorageWorking } from './app/storage-fallback'
import { i18nReady } from './lib/i18n'

// The console is imported only once the browser's storage answers, or is
// replaced: Grafana reads it while its modules load.
keepStorageWorking()

// @grafana/ui calls its `t()` at module scope; the app is imported only once
// the shared i18n instance is ready (the dev build throws otherwise).
await i18nReady
const { App } = await import('./App')

const root = document.getElementById('root')
if (!root) throw new Error('#root missing')
createRoot(root).render(
  <StrictMode>
    <App />
  </StrictMode>
)
