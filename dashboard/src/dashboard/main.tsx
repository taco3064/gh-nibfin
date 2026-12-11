import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'

import { App } from '@/dashboard/App'
import { DataSourceContext } from '@/lib/data-source'
import { localSource } from '@/lib/local-source'
import { applyCspNonce } from '@/lib/nonce'
import { applyTheme } from '@/lib/theme'
import '@/styles/theme.css'

applyCspNonce()
applyTheme()

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <DataSourceContext value={localSource()}>
      <App />
    </DataSourceContext>
  </StrictMode>,
)
