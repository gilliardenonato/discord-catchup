import {useEffect, useMemo, useState} from 'react'
import {ClearOverride, GetCatchup, GetCatchupRange, GetMonitoringStatus, MarkResolved, OpenConversation} from '../wailsjs/go/main/App'
import {BrowserOpenURL, EventsOn} from '../wailsjs/runtime/runtime'
import {CatchupItem, HOUR_PRESETS, MonitoringStatus, StatusFilter} from './types'
import AIOnboarding from './AIOnboarding'
import SettingsScreen from './SettingsScreen'
import ConversationModal from './ConversationModal'

// Shown one at a time, rotating, while GetCatchup is off summarizing
// something new with the local AI — which can take a while on CPU.
const LOADING_MESSAGES = [
  'Carregando…',
  'Colocando lenha na fogueira…',
  'Aguenta um pouco…',
  'Cutucando o modelo com uma vara…',
  'Quase lá…',
  'Resumindo a novela toda…',
  'Prometo que já vai…',
]

function LoadingMessage() {
  const [index, setIndex] = useState(0)
  useEffect(() => {
    const id = setInterval(() => setIndex((i) => (i + 1) % LOADING_MESSAGES.length), 2500)
    return () => clearInterval(id)
  }, [])
  return <p className="text-[var(--text-muted)]">{LOADING_MESSAGES[index]}</p>
}

// Lower = more urgent. Drives both group and card ordering.
const PRIORITY_RANK: Record<string, number> = {action: 0, follow: 1, unavailable: 2, resolved: 3}

const relativeTimeFormatter = new Intl.RelativeTimeFormat('pt-BR', {numeric: 'auto'})

function formatRelative(iso: string): string {
  const diffMin = Math.round((Date.now() - new Date(iso).getTime()) / 60000)
  if (Math.abs(diffMin) < 60) return relativeTimeFormatter.format(-diffMin, 'minute')
  const diffHour = Math.round(diffMin / 60)
  if (Math.abs(diffHour) < 24) return relativeTimeFormatter.format(-diffHour, 'hour')
  return relativeTimeFormatter.format(-Math.round(diffHour / 24), 'day')
}

const STATUS_META: Record<CatchupItem['status'], { label: string; emoji: string; classes: string }> = {
  action: {label: 'PRECISA DE VOCÊ', emoji: '🔴', classes: 'bg-[var(--status-action-bg)] border-[var(--status-action-border)] text-[var(--status-action-text)]'},
  follow: {label: 'ACOMPANHAR', emoji: '🟡', classes: 'bg-[var(--status-follow-bg)] border-[var(--status-follow-border)] text-[var(--status-follow-text)]'},
  resolved: {label: 'RESOLVIDO', emoji: '🟢', classes: 'bg-[var(--status-resolved-bg)] border-[var(--status-resolved-border)] text-[var(--status-resolved-text)]'},
  unavailable: {label: 'SEM RESUMO', emoji: '⚪', classes: 'bg-[var(--surface-2)]/40 border-[var(--border)] text-[var(--text-secondary)]'},
}

function Card({item, onChanged, onShowDetail}: { item: CatchupItem; onChanged: () => void; onShowDetail: (id: number) => void }) {
  const [openError, setOpenError] = useState<string | null>(null)
  const [overrideBusy, setOverrideBusy] = useState(false)
  const [overrideError, setOverrideError] = useState<string | null>(null)
  const meta = STATUS_META[item.status] ?? STATUS_META.unavailable

  async function handleOpen() {
    setOpenError(null)
    try {
      const url = await OpenConversation(item.conversationId)
      BrowserOpenURL(url)
    } catch (err) {
      setOpenError(String(err))
    }
  }

  async function handleMarkResolved() {
    setOverrideBusy(true)
    setOverrideError(null)
    try {
      await MarkResolved(item.conversationId)
      onChanged()
    } catch (err) {
      setOverrideError(String(err))
    } finally {
      setOverrideBusy(false)
    }
  }

  async function handleUndo() {
    setOverrideBusy(true)
    setOverrideError(null)
    try {
      await ClearOverride(item.conversationId)
      onChanged()
    } catch (err) {
      setOverrideError(String(err))
    } finally {
      setOverrideBusy(false)
    }
  }

  return (
    <div className={`rounded-lg border p-4 ${meta.classes}`}>
      <div className="text-xs font-semibold tracking-wide opacity-80">
        {meta.emoji} {meta.label}
        {item.manualOverride && <span className="ml-2 opacity-70">(marcado manualmente)</span>}
      </div>

      {item.error ? (
        <>
          <div className="mt-2 text-lg font-medium text-[var(--text)]">{item.server} · {item.channel}</div>
          <p className="mt-1 text-sm opacity-70">{item.error}</p>
        </>
      ) : (
        <>
          <div className="mt-2 text-lg font-medium text-[var(--text)]">{item.title}</div>
          <div className="text-sm opacity-70">{item.server} · {item.channel} · {formatRelative(item.opened)}</div>
          <p className="mt-2 text-sm text-[var(--text)]">{item.summary}</p>
          {item.action && (
            <p className="mt-1 text-sm text-[var(--text-secondary)]"><span className="opacity-70">Ação:</span> {item.action}</p>
          )}
        </>
      )}

      <div className="mt-3 flex items-center gap-3">
        <button
          onClick={() => onShowDetail(item.conversationId)}
          className="rounded bg-[var(--surface-2)] px-3 py-1.5 text-sm text-[var(--text)] hover:bg-[var(--surface-3)]"
        >
          Ver detalhes
        </button>
        <button
          onClick={handleOpen}
          className="rounded bg-[var(--surface-2)] px-3 py-1.5 text-sm text-[var(--text)] hover:bg-[var(--surface-3)]"
        >
          Abrir conversa
        </button>

        {!item.error && item.manualOverride && (
          <button
            onClick={handleUndo}
            disabled={overrideBusy}
            className="rounded bg-[var(--surface-2)] px-3 py-1.5 text-sm text-[var(--text)] hover:bg-[var(--surface-3)] disabled:opacity-50"
          >
            Desfazer
          </button>
        )}
        {!item.error && !item.manualOverride && item.status !== 'resolved' && (
          <button
            onClick={handleMarkResolved}
            disabled={overrideBusy}
            className="rounded bg-[var(--surface-2)] px-3 py-1.5 text-sm text-[var(--text)] hover:bg-[var(--surface-3)] disabled:opacity-50"
          >
            Marcar como resolvido
          </button>
        )}

        {item.cached && <span className="text-xs opacity-50">(cache)</span>}
      </div>
      {openError && <p className="mt-2 text-xs text-[var(--text-muted)]">{openError}</p>}
      {overrideError && <p className="mt-2 text-xs text-[var(--text-muted)]">{overrideError}</p>}
    </div>
  )
}

function StatusBadge({status, onClickConfigure}: { status: MonitoringStatus | null; onClickConfigure: () => void }) {
  if (!status) return null

  let text: string
  let dotClass: string
  if (status.error) {
    text = `Erro: ${status.error}`
    dotClass = 'bg-red-500'
  } else if (status.watching) {
    text = `Escutando como ${status.username}`
    dotClass = 'bg-green-500'
  } else if (status.paused) {
    text = 'Pausado (bandeja do sistema)'
    dotClass = 'bg-yellow-500'
  } else {
    text = 'Nenhum canal configurado'
    dotClass = 'bg-[var(--text-faint)]'
  }

  return (
    <button onClick={onClickConfigure} className="mt-3 flex items-center gap-2 text-xs text-[var(--text-muted)] hover:text-[var(--text)]">
      <span className={`inline-block w-2 h-2 rounded-full ${dotClass}`}/>
      {text}
      <span className="underline">configurações</span>
    </button>
  )
}

const CUSTOM_PERIOD = 'custom'

// Defaults for the "Personalizado" date-range picker's From/To inputs —
// last 7 days, in the browser's local time, formatted as YYYY-MM-DD (what
// <input type="date"> and GetCatchupRange both expect).
function isoDate(d: Date): string {
  return d.toISOString().slice(0, 10)
}

function App() {
  const [screen, setScreen] = useState<'home' | 'settings'>('home')
  const [hours, setHours] = useState<number>(6)
  const [rangeMode, setRangeMode] = useState(false)
  const [rangeFrom, setRangeFrom] = useState(() => isoDate(new Date(Date.now() - 7 * 24 * 60 * 60 * 1000)))
  const [rangeTo, setRangeTo] = useState(() => isoDate(new Date()))
  const [search, setSearch] = useState('')
  const [statusFilter, setStatusFilter] = useState<StatusFilter>('all')
  const [items, setItems] = useState<CatchupItem[]>([])
  const [loading, setLoading] = useState(false)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [loaded, setLoaded] = useState(false)
  const [status, setStatus] = useState<MonitoringStatus | null>(null)
  const [detailId, setDetailId] = useState<number | null>(null)

  useEffect(() => {
    return EventsOn('open-conversation', (id: number) => setDetailId(id))
  }, [])

  useEffect(() => {
    async function poll() {
      try {
        setStatus(await GetMonitoringStatus())
      } catch {
        // status polling failing silently is fine — it's just a UI badge
      }
    }
    poll()
    const id = setInterval(poll, 5000)
    return () => clearInterval(id)
  }, [])

  // Loads the selected period on mount / whenever it changes. Range mode is
  // only (re)loaded explicitly via "Aplicar" — there's no sensible "on
  // change" for a two-field date range while the user is still picking.
  useEffect(() => {
    if (!rangeMode) loadCatchup(hours)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [hours, rangeMode])

  // Refreshes the list the moment the background watcher actually saves a
  // new conversation, pushed from Go, instead of polling GetCatchup
  // blindly on a timer (most polls would just re-hit the cache for
  // nothing). A slow fallback poll covers the unlikely case of a missed
  // event. Range mode looks at a fixed past window, so a live watcher event
  // wouldn't change it, skip refreshing while it's active.
  useEffect(() => {
    if (rangeMode) return
    const unsubscribe = EventsOn('conversation-saved', () => refreshCatchup(hours))
    const id = setInterval(() => refreshCatchup(hours), 90000)
    return () => {
      unsubscribe()
      clearInterval(id)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [hours, rangeMode])

  async function loadCatchup(h: number) {
    setHours(h)
    setLoading(true)
    setLoadError(null)
    setLoaded(false)
    try {
      const result = await GetCatchup(h)
      setItems(result ?? [])
      setLoaded(true)
    } catch (err) {
      setLoadError(String(err))
    } finally {
      setLoading(false)
    }
  }

  // Same as loadCatchup, but silent — used by the background refresh so it
  // doesn't flash "Carregando…" and hide the list every 20 seconds.
  async function refreshCatchup(h: number) {
    try {
      const result = await GetCatchup(h)
      setItems(result ?? [])
    } catch {
      // a background refresh failing silently is fine — the next manual
      // click (or the next periodic tick) will surface it for real
    }
  }

  async function applyRange() {
    setLoading(true)
    setLoadError(null)
    setLoaded(false)
    try {
      const result = await GetCatchupRange(rangeFrom, rangeTo)
      setItems(result ?? [])
      setLoaded(true)
    } catch (err) {
      setLoadError(String(err))
    } finally {
      setLoading(false)
    }
  }

  function handlePeriodChange(value: string) {
    if (value === CUSTOM_PERIOD) {
      setRangeMode(true)
      return
    }
    setRangeMode(false)
    setHours(Number(value))
  }

  // Search and status filter operate on whatever's already loaded for the
  // selected period — no separate backend query, since the period dropdown
  // can already be pushed as far back as needed (custom hours).
  const visibleItems = items.filter((item) => {
    if (statusFilter === 'resolved' && item.status !== 'resolved') return false
    if (statusFilter === 'pending' && item.status === 'resolved') return false
    const query = search.trim().toLowerCase()
    if (query) {
      const haystack = `${item.title} ${item.summary} ${item.server} ${item.channel}`.toLowerCase()
      if (!haystack.includes(query)) return false
    }
    return true
  })

  // Groups by server, urgent servers (containing an "action" item) first;
  // within a group, urgent cards first. Native <details> handles collapse
  // for free, no extra state needed.
  const groups = useMemo(() => {
    const byServer = new Map<string, CatchupItem[]>()
    for (const item of visibleItems) {
      const list = byServer.get(item.server) ?? []
      list.push(item)
      byServer.set(item.server, list)
    }
    return [...byServer.entries()]
      .map(([server, groupItems]) => ({
        server,
        items: groupItems.slice().sort((a, b) =>
          (PRIORITY_RANK[a.status] ?? 9) - (PRIORITY_RANK[b.status] ?? 9) ||
          new Date(b.opened).getTime() - new Date(a.opened).getTime()
        ),
        rank: Math.min(...groupItems.map((i) => PRIORITY_RANK[i.status] ?? 9)),
      }))
      .sort((a, b) => a.rank - b.rank || a.server.localeCompare(b.server))
  }, [visibleItems])

  const pendingCount = items.filter((i) => i.status === 'action' || i.status === 'follow').length
  const resolvedCount = items.filter((i) => i.status === 'resolved').length

  if (screen === 'settings') {
    return <SettingsScreen onBack={() => setScreen('home')}/>
  }

  return (
    <div className="min-h-screen bg-[var(--bg)] text-[var(--text)]">
      <div className="mx-auto max-w-5xl px-6 py-10">
        <h1 className="text-2xl font-bold">Discord Catchup</h1>
        <p className="mt-1 text-[var(--text-muted)]">O que eu perdi?</p>
        <StatusBadge status={status} onClickConfigure={() => setScreen('settings')}/>

        <div className="mt-6">
          <AIOnboarding/>
        </div>

        <div className="mt-6 flex flex-wrap items-center gap-3">
          <select
            value={rangeMode ? CUSTOM_PERIOD : String(hours)}
            onChange={(e) => handlePeriodChange(e.target.value)}
            className="rounded bg-[var(--surface-2)] px-3 py-1.5 text-sm text-[var(--text)]"
          >
            {HOUR_PRESETS.map((p) => (
              <option key={p.hours} value={p.hours}>{p.label}</option>
            ))}
            <option value={CUSTOM_PERIOD}>Personalizado…</option>
          </select>

          {rangeMode && (
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-sm text-[var(--text-muted)]">De</span>
              <input
                type="date"
                value={rangeFrom}
                max={rangeTo}
                onChange={(e) => setRangeFrom(e.target.value)}
                className="rounded bg-[var(--surface-2)] px-2 py-1.5 text-sm text-[var(--text)]"
              />
              <span className="text-sm text-[var(--text-muted)]">até</span>
              <input
                type="date"
                value={rangeTo}
                min={rangeFrom}
                onChange={(e) => setRangeTo(e.target.value)}
                className="rounded bg-[var(--surface-2)] px-2 py-1.5 text-sm text-[var(--text)]"
              />
              <button
                onClick={applyRange}
                className="rounded bg-[var(--surface-2)] px-3 py-1.5 text-sm text-[var(--text)] hover:bg-[var(--surface-3)]"
              >
                Aplicar
              </button>
            </div>
          )}
        </div>

        <div className="mt-3 flex flex-wrap items-center gap-3">
          <select
            value={statusFilter}
            onChange={(e) => setStatusFilter(e.target.value as StatusFilter)}
            className="rounded bg-[var(--surface-2)] px-3 py-1.5 text-sm text-[var(--text)]"
          >
            <option value="all">Todos os status</option>
            <option value="pending">Pendentes</option>
            <option value="resolved">Resolvidos</option>
          </select>

          <input
            type="text"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Buscar por título, servidor, canal…"
            className="min-w-[220px] flex-1 rounded bg-[var(--surface-2)] px-3 py-1.5 text-sm text-[var(--text)] placeholder:text-[var(--text-faint)] outline-none"
          />
        </div>

        {!loading && !loadError && loaded && items.length > 0 && (
          <p className="mt-6 text-sm text-[var(--text-muted)]">
            {pendingCount} pendente{pendingCount !== 1 ? 's' : ''} · {resolvedCount} resolvido{resolvedCount !== 1 ? 's' : ''}
          </p>
        )}

        <div className="mt-4 space-y-6">
          {loading && <LoadingMessage/>}
          {loadError && <p className="text-red-400">Erro: {loadError}</p>}
          {!loading && !loadError && loaded && items.length === 0 && (
            <p className="text-[var(--text-muted)]">Nada por aqui nesse período. 🎉</p>
          )}
          {!loading && !loadError && loaded && items.length > 0 && visibleItems.length === 0 && (
            <p className="text-[var(--text-muted)]">Nada bate com esse filtro/busca.</p>
          )}
          {!loading && !loaded && !loadError && (
            <p className="text-[var(--text-faint)]">Escolha um período acima pra ver o que você perdeu.</p>
          )}
          {groups.map((group) => (
            <details key={group.server} open className="group">
              <summary className="cursor-pointer text-sm font-semibold text-[var(--text-secondary)] mb-3 select-none">
                {group.server} <span className="font-normal opacity-60">({group.items.length})</span>
              </summary>
              <div className="grid gap-5 sm:grid-cols-2 lg:gap-6">
                {group.items.map((item) => (
                  <Card
                    key={item.conversationId}
                    item={item}
                    onChanged={() => (rangeMode ? applyRange() : refreshCatchup(hours))}
                    onShowDetail={setDetailId}
                  />
                ))}
              </div>
            </details>
          ))}
        </div>
      </div>

      {detailId !== null && (
        <ConversationModal conversationId={detailId} onClose={() => setDetailId(null)}/>
      )}
    </div>
  )
}

export default App
