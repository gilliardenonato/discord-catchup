import {useEffect, useState} from 'react'
import {GetAIStatus, SetupAI} from '../wailsjs/go/main/App'
import {EventsOn} from '../wailsjs/runtime/runtime'
import {AISetupProgress, AIStatus} from './types'

function formatBytes(n: number | undefined): string {
  if (!n) return ''
  const gb = n / 1e9
  if (gb >= 0.1) return `${gb.toFixed(2)} GB`
  return `${(n / 1e6).toFixed(0)} MB`
}

export default function AIOnboarding() {
  const [status, setStatus] = useState<AIStatus | null>(null)
  const [running, setRunning] = useState(false)
  const [progress, setProgress] = useState<AISetupProgress | null>(null)

  async function refreshStatus() {
    try {
      setStatus(await GetAIStatus())
    } catch {
      // leave status as-is — clicking the button will surface a real error
    }
  }

  useEffect(() => {
    refreshStatus()
  }, [])

  useEffect(() => {
    return EventsOn('ai-setup-progress', (p: AISetupProgress) => {
      setProgress(p)
      if (p.stage === 'done' || p.stage === 'error') {
        setRunning(false)
      }
      if (p.stage === 'done') {
        refreshStatus()
      }
    })
  }, [])

  async function handleSetup() {
    setRunning(true)
    setProgress(null)
    try {
      await SetupAI()
    } catch {
      // the ai-setup-progress "error" event already carries the real message
    }
  }

  if (!status) return null
  if (status.ollamaReachable && status.modelPulled) return null

  const percent =
    progress?.total && progress.total > 0
      ? Math.min(100, Math.round((100 * (progress.completed ?? 0)) / progress.total))
      : null

  return (
    <div className="rounded-lg border border-[var(--border)] bg-[var(--surface)] p-4 mb-6">
      <h2 className="font-semibold text-[var(--text)]">IA local ainda não configurada</h2>
      <p className="mt-1 text-sm text-[var(--text-muted)]">
        Modelo recomendado: <span className="text-[var(--text)]">{status.model}</span> — download aproximado de ~2,5 GB.
      </p>

      {running && progress && progress.stage !== 'error' && (
        <div className="mt-3">
          <p className="text-sm text-[var(--text-secondary)]">
            {progress.message}
            {percent !== null && ` (${percent}% — ${formatBytes(progress.completed)} / ${formatBytes(progress.total)})`}
          </p>
          {percent !== null && (
            <div className="mt-1 h-1.5 w-full rounded-full bg-[var(--surface-2)] overflow-hidden">
              <div className="h-full bg-[var(--accent-bg)]" style={{width: `${percent}%`}}/>
            </div>
          )}
        </div>
      )}

      {progress?.stage === 'error' && (
        <p className="mt-2 text-sm text-red-400">{progress.message}</p>
      )}

      <button
        onClick={handleSetup}
        disabled={running}
        className="mt-3 rounded bg-[var(--accent-bg)] text-[var(--accent-text)] px-3 py-1.5 text-sm font-medium disabled:opacity-50"
      >
        {running ? 'Configurando…' : 'Configurar automaticamente'}
      </button>
    </div>
  )
}
