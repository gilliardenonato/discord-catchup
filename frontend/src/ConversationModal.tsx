import {useEffect, useState} from 'react'
import {GetConversation, OpenConversation} from '../wailsjs/go/main/App'
import {BrowserOpenURL} from '../wailsjs/runtime/runtime'
import {ConversationDetail, Message} from './types'

function Transcript({messages}: { messages: Message[] }) {
  if (messages.length === 0) return <p className="text-sm text-[var(--text-faint)]">(vazio)</p>
  return (
    <div className="space-y-1.5">
      {messages.map((m) => (
        <p key={m.ID} className="text-sm text-[var(--text)]">
          <span className="text-[var(--text-secondary)]">{m.Author}:</span> {m.Content}
        </p>
      ))}
    </div>
  )
}

export default function ConversationModal({conversationId, onClose}: { conversationId: number; onClose: () => void }) {
  const [detail, setDetail] = useState<ConversationDetail | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [openError, setOpenError] = useState<string | null>(null)

  useEffect(() => {
    GetConversation(conversationId)
      .then(setDetail)
      .catch((err) => setError(String(err)))
  }, [conversationId])

  async function handleOpen() {
    setOpenError(null)
    try {
      BrowserOpenURL(await OpenConversation(conversationId))
    } catch (err) {
      setOpenError(String(err))
    }
  }

  return (
    <div className="fixed inset-0 bg-black/60 flex items-center justify-center p-6 z-10" onClick={onClose}>
      <div
        className="bg-[var(--surface)] border border-[var(--border)] rounded-lg max-w-lg w-full max-h-[80vh] flex flex-col"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="p-4 border-b border-[var(--border)] flex items-start justify-between">
          <div>
            <h2 className="text-lg font-semibold text-[var(--text)]">{detail?.summary?.title ?? 'Conversa'}</h2>
            {detail && <p className="text-sm text-[var(--text-muted)]">{detail.server} · {detail.channel}</p>}
          </div>
          <button onClick={onClose} className="text-[var(--text-faint)] hover:text-[var(--text)]">✕</button>
        </div>

        <div className="overflow-y-auto p-4 flex-1 space-y-4">
          {error && <p className="text-red-400 text-sm">{error}</p>}
          {!error && !detail && <p className="text-[var(--text-muted)]">Carregando…</p>}

          {detail?.summary && (
            <div>
              <p className="text-sm text-[var(--text)]">{detail.summary.summary}</p>
              {detail.summary.action && (
                <p className="mt-1 text-sm text-[var(--text-secondary)]">
                  <span className="opacity-70">Ação:</span> {detail.summary.action}
                </p>
              )}
            </div>
          )}

          {detail && (
            <details open>
              <summary className="cursor-pointer text-sm font-medium text-[var(--text-secondary)] mb-2 select-none">
                Contexto enviado pra IA ({detail.filteredMessages.length})
              </summary>
              <Transcript messages={detail.filteredMessages}/>
            </details>
          )}

          {detail && (
            <details>
              <summary className="cursor-pointer text-sm font-medium text-[var(--text-secondary)] mb-2 select-none">
                Transcript completo ({detail.messages.length})
              </summary>
              <Transcript messages={detail.messages}/>
            </details>
          )}

          {openError && <p className="text-xs text-[var(--text-muted)]">{openError}</p>}
        </div>

        <div className="p-4 border-t border-[var(--border)] flex justify-end gap-2">
          <button onClick={onClose} className="rounded px-3 py-1.5 text-sm text-[var(--text-secondary)] hover:bg-[var(--surface-2)]">
            Fechar
          </button>
          <button
            onClick={handleOpen}
            className="rounded bg-[var(--accent-bg)] text-[var(--accent-text)] px-3 py-1.5 text-sm font-medium"
          >
            Abrir no Discord
          </button>
        </div>
      </div>
    </div>
  )
}
