import { useState } from 'react'
import { AlertRulesPanel } from './components/AlertRulesPanel'
import { GeofencePanel } from './components/GeofencePanel'
import { HistoryPanel } from './components/HistoryPanel'
import { LiveAlerts, StreamBadge } from './components/LiveAlerts'
import { MapView } from './components/MapView'
import { VehiclePanel } from './components/VehiclePanel'
import { useWorkspace, type Tab } from './workspace'

const TABS: { id: Tab; label: string }[] = [
  { id: 'geofences', label: 'Geofences' },
  { id: 'vehicles', label: 'Vehicles' },
  { id: 'rules', label: 'Alert rules' },
  { id: 'history', label: 'History' },
]

export default function App() {
  const { tab, setTab, setMapMode, unseenAlerts, markAlertsSeen, streamStatus } = useWorkspace()
  const [feedOpen, setFeedOpen] = useState(false)

  const switchTab = (next: Tab) => {
    setMapMode('idle') // leave any drawing/placing mode tied to the old tab
    setTab(next)
  }

  return (
    <div className="app">
      <header className="topbar">
        <div className="brand">
          <svg viewBox="0 0 32 32" width="22" height="22" aria-hidden="true">
            <path d="M16 2c-5.5 0-10 4.3-10 9.7C6 19 16 30 16 30s10-11 10-18.3C26 6.3 21.5 2 16 2z" fill="currentColor" />
            <circle cx="16" cy="12" r="4" fill="var(--surface)" />
          </svg>
          <span>Geofence Tracker</span>
        </div>
        <div className="topbar-right">
          <StreamBadge status={streamStatus} />
          <button
            type="button"
            className="btn btn-secondary btn-sm feed-toggle"
            onClick={() => {
              setFeedOpen((o) => !o)
              markAlertsSeen()
            }}
            aria-expanded={feedOpen}
          >
            Alerts{unseenAlerts > 0 && <span className="count">{unseenAlerts > 99 ? '99+' : unseenAlerts}</span>}
          </button>
        </div>
      </header>

      <div className="layout">
        <aside className="sidebar">
          <nav className="tabs" role="tablist">
            {TABS.map((t) => (
              <button
                key={t.id}
                role="tab"
                type="button"
                aria-selected={tab === t.id}
                className={`tab ${tab === t.id ? 'tab-on' : ''}`}
                onClick={() => switchTab(t.id)}
              >
                {t.label}
              </button>
            ))}
          </nav>
          <div className="panel" role="tabpanel">
            {tab === 'geofences' && <GeofencePanel />}
            {tab === 'vehicles' && <VehiclePanel />}
            {tab === 'rules' && <AlertRulesPanel />}
            {tab === 'history' && <HistoryPanel />}
          </div>
        </aside>

        <main className="main">
          <MapView />
        </main>

        <aside className={`feed ${feedOpen ? 'feed-open' : ''}`} onMouseEnter={markAlertsSeen}>
          <LiveAlerts onClose={() => setFeedOpen(false)} />
        </aside>
      </div>
    </div>
  )
}
