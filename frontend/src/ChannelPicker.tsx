import {useEffect, useMemo, useState} from 'react'
import {ListAvailableChannels, GetWatchedChannels, SetWatchedChannels} from '../wailsjs/go/main/App'
import {AvailableChannel, ChannelOverride, WatchedChannel} from './types'

function channelKey(c: { guildId: string; channelId: string }) {
  return `${c.guildId}:${c.channelId}`
}

const DEFAULT_OVERRIDE: ChannelOverride = {ignoreBots: false, inactivitySeconds: 0, mergeWindowSeconds: 0}

function ChannelSettings({override, onChange}: { override: ChannelOverride; onChange: (next: ChannelOverride) => void }) {
  return (
    <div className="mt-1.5 ml-6 flex flex-col gap-1.5 rounded bg-[var(--bg)]/60 p-2 text-xs text-[var(--text-muted)]">
      <label className="flex items-center gap-2">
        <input
          type="checkbox"
          checked={override.ignoreBots}
          onChange={(e) => onChange({...override, ignoreBots: e.target.checked})}
        />
        Ignorar menções vindas de bots
      </label>
      <label className="flex items-center gap-2">
        Inatividade personalizada (segundos, 0 = padrão global)
        <input
          type="number"
          min={0}
          value={override.inactivitySeconds}
          onChange={(e) => onChange({...override, inactivitySeconds: Math.max(0, Number(e.target.value) || 0)})}
          className="w-20 rounded bg-[var(--surface-2)] px-1.5 py-0.5 text-[var(--text)]"
        />
      </label>
      <label className="flex items-center gap-2">
        Janela de merge personalizada (segundos, 0 = padrão global)
        <input
          type="number"
          min={0}
          value={override.mergeWindowSeconds}
          onChange={(e) => onChange({...override, mergeWindowSeconds: Math.max(0, Number(e.target.value) || 0)})}
          className="w-20 rounded bg-[var(--surface-2)] px-1.5 py-0.5 text-[var(--text)]"
        />
      </label>
    </div>
  )
}

function GuildSection({
  guildName,
  channels,
  selected,
  overrides,
  expandedKey,
  onToggleChannel,
  onToggleAll,
  onToggleExpanded,
  onOverrideChange,
  defaultOpen,
}: {
  guildName: string
  channels: AvailableChannel[]
  selected: Set<string>
  overrides: Map<string, ChannelOverride>
  expandedKey: string | null
  onToggleChannel: (c: AvailableChannel) => void
  onToggleAll: (channels: AvailableChannel[], checked: boolean) => void
  onToggleExpanded: (key: string) => void
  onOverrideChange: (key: string, next: ChannelOverride) => void
  defaultOpen: boolean
}) {
  const [open, setOpen] = useState(defaultOpen)
  const selectedCount = channels.filter((c) => selected.has(channelKey(c))).length
  const allSelected = selectedCount === channels.length

  return (
    <div className="border border-[var(--border)] rounded-md overflow-hidden">
      <button
        onClick={() => setOpen((o) => !o)}
        className="w-full flex items-center justify-between px-3 py-2 bg-[var(--surface-2)]/50 hover:bg-[var(--surface-2)] text-left"
      >
        <span className="text-sm font-medium text-[var(--text)]">{guildName}</span>
        <span className="flex items-center gap-2 text-xs text-[var(--text-muted)]">
          {selectedCount > 0 && (
            <span className="rounded-full bg-[var(--surface-3)] px-2 py-0.5 text-[var(--text)]">
              {selectedCount}/{channels.length}
            </span>
          )}
          <span className={`text-lg leading-none transition-transform ${open ? 'rotate-90' : ''}`}>›</span>
        </span>
      </button>

      {open && (
        <div className="p-3 space-y-1.5 bg-[var(--surface)]/50">
          <label className="flex items-center gap-2 text-xs text-[var(--text-muted)] pb-1 mb-1 border-b border-[var(--border)]">
            <input
              type="checkbox"
              checked={allSelected}
              onChange={(e) => onToggleAll(channels, e.target.checked)}
            />
            {allSelected ? 'Desmarcar todos' : 'Marcar todos'}
          </label>
          {channels.map((c) => {
            const key = channelKey(c)
            const isSelected = selected.has(key)
            return (
              <div key={key}>
                <div className="flex items-center gap-2 text-sm text-[var(--text)]">
                  <label className="flex items-center gap-2 flex-1">
                    <input type="checkbox" checked={isSelected} onChange={() => onToggleChannel(c)}/>
                    #{c.channelName}
                  </label>
                  {isSelected && (
                    <button
                      onClick={() => onToggleExpanded(key)}
                      title="Configurações do canal"
                      className="text-[var(--text-faint)] hover:text-[var(--text)]"
                    >
                      ⚙
                    </button>
                  )}
                </div>
                {isSelected && expandedKey === key && (
                  <ChannelSettings
                    override={overrides.get(key) ?? DEFAULT_OVERRIDE}
                    onChange={(next) => onOverrideChange(key, next)}
                  />
                )}
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}

export default function ChannelPicker({onClose, onSaved}: { onClose: () => void; onSaved: () => void }) {
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [channels, setChannels] = useState<AvailableChannel[]>([])
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [overrides, setOverrides] = useState<Map<string, ChannelOverride>>(new Map())
  const [expandedKey, setExpandedKey] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const [initialWatchedKeys, setInitialWatchedKeys] = useState<Set<string>>(new Set())

  useEffect(() => {
    (async () => {
      try {
        const [available, watched] = await Promise.all([
          ListAvailableChannels(),
          GetWatchedChannels(),
        ])
        setChannels(available ?? [])
        const watchedList = watched ?? []
        const watchedKeys = new Set(watchedList.map(channelKey))
        setSelected(watchedKeys)
        setInitialWatchedKeys(watchedKeys)
        setOverrides(new Map(watchedList.map((c) => [channelKey(c), {
          ignoreBots: c.ignoreBots,
          inactivitySeconds: c.inactivitySeconds,
          mergeWindowSeconds: c.mergeWindowSeconds,
        }])))
      } catch (err) {
        setError(String(err))
      } finally {
        setLoading(false)
      }
    })()
  }, [])

  function toggleChannel(c: AvailableChannel) {
    const key = channelKey(c)
    setSelected((prev) => {
      const next = new Set(prev)
      if (next.has(key)) next.delete(key)
      else next.add(key)
      return next
    })
  }

  function toggleAllInGuild(guildChannels: AvailableChannel[], checked: boolean) {
    setSelected((prev) => {
      const next = new Set(prev)
      for (const c of guildChannels) {
        const key = channelKey(c)
        if (checked) next.add(key)
        else next.delete(key)
      }
      return next
    })
  }

  function updateOverride(key: string, next: ChannelOverride) {
    setOverrides((prev) => new Map(prev).set(key, next))
  }

  async function handleSave() {
    setSaving(true)
    setError(null)
    try {
      const chosen: WatchedChannel[] = channels
        .filter((c) => selected.has(channelKey(c)))
        .map((c) => ({...c, ...(overrides.get(channelKey(c)) ?? DEFAULT_OVERRIDE)}))
      await SetWatchedChannels(chosen)
      onSaved()
    } catch (err) {
      setError(String(err))
    } finally {
      setSaving(false)
    }
  }

  const byGuild = useMemo(() => {
    const map = new Map<string, AvailableChannel[]>()
    for (const c of channels) {
      const list = map.get(c.guildName) ?? []
      list.push(c)
      map.set(c.guildName, list)
    }
    return map
  }, [channels])

  const totalSelected = selected.size

  return (
    <div className="fixed inset-0 bg-black/60 flex items-center justify-center p-6 z-10">
      <div className="bg-[var(--surface)] border border-[var(--border)] rounded-lg max-w-md w-full max-h-[80vh] flex flex-col">
        <div className="p-4 border-b border-[var(--border)]">
          <h2 className="text-lg font-semibold">Quais canais quer acompanhar?</h2>
          <p className="text-sm text-[var(--text-muted)] mt-1">
            O app escuta menção nesses canais em segundo plano. Use o ⚙ num canal marcado pra ajustar ele individualmente.
            {totalSelected > 0 && ` ${totalSelected} selecionado${totalSelected > 1 ? 's' : ''}.`}
          </p>
        </div>

        <div className="overflow-y-auto p-4 flex-1 space-y-2">
          {loading && <p className="text-[var(--text-muted)]">Conectando no Discord…</p>}
          {error && <p className="text-red-400 text-sm">{error}</p>}
          {!loading && !error && channels.length === 0 && (
            <p className="text-[var(--text-muted)]">Nenhum canal de texto encontrado.</p>
          )}
          {[...byGuild.entries()].map(([guildName, list]) => (
            <GuildSection
              key={guildName}
              guildName={guildName}
              channels={list}
              selected={selected}
              overrides={overrides}
              expandedKey={expandedKey}
              onToggleChannel={toggleChannel}
              onToggleAll={toggleAllInGuild}
              onToggleExpanded={(key) => setExpandedKey((prev) => (prev === key ? null : key))}
              onOverrideChange={updateOverride}
              defaultOpen={list.some((c) => initialWatchedKeys.has(channelKey(c)))}
            />
          ))}
        </div>

        <div className="p-4 border-t border-[var(--border)] flex justify-end gap-2">
          <button onClick={onClose} className="rounded px-3 py-1.5 text-sm text-[var(--text-secondary)] hover:bg-[var(--surface-2)]">
            Cancelar
          </button>
          <button
            onClick={handleSave}
            disabled={loading || saving}
            className="rounded bg-[var(--accent-bg)] text-[var(--accent-text)] px-3 py-1.5 text-sm font-medium disabled:opacity-50"
          >
            {saving ? 'Salvando…' : 'Salvar'}
          </button>
        </div>
      </div>
    </div>
  )
}
