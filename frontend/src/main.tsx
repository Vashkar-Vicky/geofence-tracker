import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Toaster } from 'sonner'
import 'leaflet/dist/leaflet.css'
import './styles.css'
import App from './App'
import { ApiError } from './api/client'
import { WorkspaceProvider } from './workspace'

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 10_000,
      refetchOnWindowFocus: true,
      // Don't hammer the server on client errors (400/404); retry network blips.
      retry: (count, err) => count < 2 && !(err instanceof ApiError && err.status >= 400 && err.status < 500),
    },
  },
})

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <WorkspaceProvider>
        <App />
        {/* Bottom-center keeps toasts clear of the top bar and the alerts drawer on the right. */}
        <Toaster position="bottom-center" richColors closeButton visibleToasts={4} />
      </WorkspaceProvider>
    </QueryClientProvider>
  </StrictMode>,
)
