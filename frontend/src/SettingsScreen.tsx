import {useEffect, useState} from 'react'
import {
  AddCustomFilter,
  GetAutostartEnabled,
  GetCustomFilters,
  GetInactivitySeconds,
  GetMergeWindowSeconds,
  GetResourceUsage,
  GetRetentionDays,
  RemoveCustomFilter,
  SetAutostart,
  SetInactivitySeconds,
  SetMergeWindowSeconds,
  SetRetentionDays,
  TestNotification,
} from '../wailsjs/go/main/App'
import {ResourceUsage} from './types'
import ChannelPicker from './ChannelPicker'
import {getStoredTheme, setStoredTheme, Theme} from './theme'

function ThemeToggle() {
  const [theme, setTheme] = useState<Theme>(getStoredTheme())

  function choose(next: Theme) {
    setTheme(next)
    setStoredTheme(next)
  }

  return (
    <div className="flex gap-2">
      {(['dark', 'light'] as const).map((t) => (
        <button
          key={t}
          onClick={() => choose(t)}
          className={`rounded px-3 py-1.5 text-sm ${
            theme === t
              ? 'bg-[var(--accent-bg)] text-[var(--accent-text)]'
              : 'bg-[var(--surface-2)] text-[var(--text)] hover:bg-[var(--surface-3)]'
          }`}
        >
          {t === 'dark' ? 'Escuro' : 'Claro'}
        </button>
      ))}
    </div>
  )
}

function NotificationTest() {
  const [status, setStatus] = useState<'idle' | 'sent' | 'error'>('idle')
  const [error, setError] = useState<string | null>(null)

  async function handleTest() {
    setStatus('idle')
    setError(null)
    try {
      await TestNotification()
      setStatus('sent')
    } catch (err) {
      setStatus('error')
      setError(String(err))
    }
  }

  return (
    <div>
      <p className="text-sm text-[var(--text-muted)]">
        Dispara uma notificação de teste, sem precisar esperar uma menção de verdade fechar.
      </p>
      <button
        onClick={handleTest}
        className="mt-2 rounded bg-[var(--surface-2)] px-3 py-1.5 text-sm text-[var(--text)] hover:bg-[var(--surface-3)]"
      >
        Testar notificação
      </button>
      {status === 'sent' && (
        <p className="mt-2 text-xs text-[var(--text-muted)]">
          Enviada. Se não apareceu, confira o Foco assistido/Não incomodar do Windows.
        </p>
      )}
      {status === 'error' && <p className="mt-2 text-xs text-red-400">{error}</p>}
    </div>
  )
}

function TimingSettings() {
  const [inactivity, setInactivity] = useState<number | null>(null)
  const [mergeWindow, setMergeWindow] = useState<number | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    Promise.all([GetInactivitySeconds(), GetMergeWindowSeconds()])
      .then(([i, m]) => {
        setInactivity(i)
        setMergeWindow(m)
      })
      .catch((err) => setError(String(err)))
  }, [])

  async function saveInactivity(seconds: number) {
    setInactivity(seconds)
    try {
      await SetInactivitySeconds(seconds)
    } catch (err) {
      setError(String(err))
    }
  }

  async function saveMergeWindow(seconds: number) {
    setMergeWindow(seconds)
    try {
      await SetMergeWindowSeconds(seconds)
    } catch (err) {
      setError(String(err))
    }
  }

  if (inactivity === null || mergeWindow === null) return null

  return (
    <div className="space-y-2">
      <p className="text-sm text-[var(--text-muted)]">
        0 = usar o padrão (5 min de inatividade, 30 min de janela de merge). Vale a partir da próxima reconexão.
      </p>
      <label className="flex items-center gap-2 text-sm text-[var(--text-secondary)]">
        Inatividade (segundos)
        <input
          type="number"
          min={0}
          value={inactivity}
          onChange={(e) => saveInactivity(Math.max(0, Number(e.target.value) || 0))}
          className="w-24 rounded bg-[var(--surface-2)] px-2 py-1 text-sm text-[var(--text)]"
        />
      </label>
      <label className="flex items-center gap-2 text-sm text-[var(--text-secondary)]">
        Janela de merge (segundos)
        <input
          type="number"
          min={0}
          value={mergeWindow}
          onChange={(e) => saveMergeWindow(Math.max(0, Number(e.target.value) || 0))}
          className="w-24 rounded bg-[var(--surface-2)] px-2 py-1 text-sm text-[var(--text)]"
        />
      </label>
      {error && <p className="text-xs text-red-400">{error}</p>}
    </div>
  )
}

const RETENTION_PRESETS = [
  {label: 'Sempre (sem limpeza automática)', days: 0},
  {label: '30 dias', days: 30},
  {label: '90 dias', days: 90},
  {label: '180 dias', days: 180},
  {label: '365 dias', days: 365},
]

function formatBytes(n: number): string {
  if (n >= 1e9) return `${(n / 1e9).toFixed(2)} GB`
  if (n >= 1e6) return `${(n / 1e6).toFixed(1)} MB`
  return `${(n / 1e3).toFixed(0)} KB`
}

function RetentionAndUsage() {
  const [days, setDays] = useState<number | null>(null)
  const [usage, setUsage] = useState<ResourceUsage | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    Promise.all([GetRetentionDays(), GetResourceUsage()])
      .then(([d, u]) => {
        setDays(d)
        setUsage(u)
      })
      .catch((err) => setError(String(err)))
  }, [])

  async function handleChange(next: number) {
    const previous = days
    setDays(next) // optimistic — SetRetentionDays is fast and rarely fails
    try {
      await SetRetentionDays(next)
    } catch (err) {
      setDays(previous)
      setError(String(err))
    }
  }

  if (days === null) return null

  return (
    <div>
      <label className="flex items-center gap-2 text-sm text-[var(--text-secondary)]">
        Manter histórico por
        <select
          value={days}
          onChange={(e) => handleChange(Number(e.target.value))}
          className="rounded bg-[var(--surface-2)] px-2 py-1 text-sm text-[var(--text)]"
        >
          {RETENTION_PRESETS.map((p) => (
            <option key={p.days} value={p.days}>{p.label}</option>
          ))}
        </select>
      </label>
      <p className="mt-2 text-xs text-[var(--text-faint)]">
        {usage
          ? `Banco de dados: ${formatBytes(usage.dbSizeBytes)} · Memória em uso: ${formatBytes(usage.memoryBytes)}`
          : 'Carregando uso de recursos…'}
      </p>
      {error && <p className="mt-2 text-xs text-red-400">{error}</p>}
    </div>
  )
}

function AutostartToggle() {
  const [enabled, setEnabled] = useState<boolean | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    GetAutostartEnabled().then(setEnabled).catch((err) => setError(String(err)))
  }, [])

  async function toggle() {
    if (enabled === null) return
    const next = !enabled
    setEnabled(next) // optimistic — SetAutostart is fast and rarely fails
    try {
      await SetAutostart(next)
    } catch (err) {
      setEnabled(!next)
      setError(String(err))
    }
  }

  if (enabled === null) return null

  return (
    <label className="flex items-center gap-2 text-sm text-[var(--text-secondary)]">
      <input type="checkbox" checked={enabled} onChange={toggle}/>
      Iniciar com o Windows
      {error && <span className="text-red-400 text-xs">({error})</span>}
    </label>
  )
}

function CustomFilters() {
  const [phrases, setPhrases] = useState<string[]>([])
  const [input, setInput] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [loaded, setLoaded] = useState(false)

  async function refresh() {
    try {
      setPhrases((await GetCustomFilters()) ?? [])
    } catch (err) {
      setError(String(err))
    } finally {
      setLoaded(true)
    }
  }

  useEffect(() => {
    refresh()
  }, [])

  async function handleAdd() {
    const phrase = input.trim()
    if (!phrase) return
    setError(null)
    try {
      await AddCustomFilter(phrase)
      setInput('')
      await refresh()
    } catch (err) {
      setError(String(err))
    }
  }

  async function handleRemove(phrase: string) {
    setError(null)
    try {
      await RemoveCustomFilter(phrase)
      await refresh()
    } catch (err) {
      setError(String(err))
    }
  }

  return (
    <div>
      <p className="text-sm text-[var(--text-muted)]">
        Frases extras que devem ser ignoradas no contexto enviado pra IA (além de "ok", "blz", "kkkk" etc, que já são cortados por padrão).
      </p>

      <div className="mt-3 flex gap-2">
        <input
          value={input}
          onChange={(e) => setInput(e.target.value)}
          onKeyDown={(e) => e.key === 'Enter' && handleAdd()}
          placeholder="ex: bora time"
          className="flex-1 rounded bg-[var(--surface-2)] px-3 py-1.5 text-sm text-[var(--text)] placeholder:text-[var(--text-faint)] outline-none"
        />
        <button
          onClick={handleAdd}
          className="rounded bg-[var(--accent-bg)] text-[var(--accent-text)] px-3 py-1.5 text-sm font-medium"
        >
          Adicionar
        </button>
      </div>

      {error && <p className="mt-2 text-xs text-red-400">{error}</p>}

      <div className="mt-3 space-y-1">
        {loaded && phrases.length === 0 && (
          <p className="text-sm text-[var(--text-faint)]">Nenhuma frase customizada ainda.</p>
        )}
        {phrases.map((p) => (
          <div key={p} className="flex items-center justify-between rounded bg-[var(--surface-2)]/50 px-3 py-1.5">
            <span className="text-sm text-[var(--text)]">{p}</span>
            <button onClick={() => handleRemove(p)} className="text-xs text-[var(--text-muted)] hover:text-[var(--text)]">
              remover
            </button>
          </div>
        ))}
      </div>
    </div>
  )
}

function Section({title, children}: { title: string; children: React.ReactNode }) {
  return (
    <div className="border-t border-[var(--border)] pt-6 mt-6 first:border-t-0 first:pt-0 first:mt-0">
      <h2 className="font-medium text-[var(--text)]">{title}</h2>
      <div className="mt-3">{children}</div>
    </div>
  )
}

export default function SettingsScreen({onBack}: { onBack: () => void }) {
  const [pickerOpen, setPickerOpen] = useState(false)

  return (
    <div className="min-h-screen bg-[var(--bg)] text-[var(--text)]">
      <div className="mx-auto max-w-2xl px-6 py-10">
        <button onClick={onBack} className="text-sm text-[var(--text-muted)] hover:text-[var(--text)]">
          ← Voltar
        </button>
        <h1 className="mt-3 text-2xl font-bold">Configurações</h1>

        <Section title="Canais monitorados">
          <button
            onClick={() => setPickerOpen(true)}
            className="rounded bg-[var(--surface-2)] px-3 py-1.5 text-sm text-[var(--text)] hover:bg-[var(--surface-3)]"
          >
            Gerenciar canais
          </button>
        </Section>

        <Section title="Inicialização">
          <AutostartToggle/>
        </Section>

        <Section title="Filtros de contexto">
          <CustomFilters/>
        </Section>

        <Section title="Tempo de espera">
          <TimingSettings/>
        </Section>

        <Section title="Notificações">
          <NotificationTest/>
        </Section>

        <Section title="Retenção e consumo">
          <RetentionAndUsage/>
        </Section>

        <Section title="Tema">
          <ThemeToggle/>
        </Section>
      </div>

      {pickerOpen && (
        <ChannelPicker onClose={() => setPickerOpen(false)} onSaved={() => setPickerOpen(false)}/>
      )}
    </div>
  )
}
