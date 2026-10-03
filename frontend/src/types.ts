// Mirrors the JSON tags on the Go structs in internal/catchup/service.go —
// kept as plain local interfaces (instead of importing Wails' generated
// model namespace) so the frontend doesn't depend on exactly how Wails
// names cross-package types, only on the JSON shape actually returned.

// Go's `status`/`priority` fields are typed as plain string (there's no Go
// equivalent of a TS string-literal union), so the values here are the
// known ones in practice, not a compiler-enforced set.
export type CatchupStatus = 'action' | 'follow' | 'resolved' | 'unavailable' | string

export interface CatchupItem {
  conversationId: number
  server: string
  channel: string
  opened: string
  title: string
  summary: string
  status: CatchupStatus
  action: string
  priority: string
  cached: boolean
  manualOverride: boolean
  error?: string
}

export interface Message {
  ID: string
  Author: string
  Content: string
  Timestamp: string
}

export interface Summary {
  title: string
  summary: string
  status: string
  action: string
  priority: string
}

export interface ConversationDetail {
  conversationId: number
  server: string
  channel: string
  opened: string
  closed: string
  messages: Message[]
  filteredMessages: Message[]
  summary?: Summary
}

export interface Settings {
  inactivitySeconds: number
  mergeWindowSeconds: number
  ollamaHost: string
  ollamaModel: string
  dbPath: string
  linkMode: string
}

export interface AvailableChannel {
  guildId: string
  guildName: string
  channelId: string
  channelName: string
}

// Per-channel overrides on top of the global inactivity/merge defaults; 0
// for the seconds fields means "use the global default", not a real
// zero-second window.
export interface ChannelOverride {
  ignoreBots: boolean
  inactivitySeconds: number
  mergeWindowSeconds: number
}

export interface WatchedChannel extends ChannelOverride {
  guildId: string
  guildName: string
  channelId: string
  channelName: string
}

export interface MonitoringStatus {
  watching: boolean
  paused: boolean
  username: string
  error?: string
}

export interface AIStatus {
  ollamaReachable: boolean
  modelPulled: boolean
  model: string
}

export interface ResourceUsage {
  dbSizeBytes: number
  memoryBytes: number
}

export interface AISetupProgress {
  stage: 'installing-ollama' | 'downloading-model' | 'testing' | 'done' | 'error'
  message: string
  completed?: number
  total?: number
}

// Preset choices for the period dropdown; "custom" reveals a free-form
// hours input instead of using one of these fixed values.
export const HOUR_PRESETS = [
  {label: '2h', hours: 2},
  {label: '6h', hours: 6},
  {label: '12h', hours: 12},
  {label: '24h', hours: 24},
  {label: '48h', hours: 48},
  {label: '7 dias', hours: 24 * 7},
  {label: '30 dias', hours: 24 * 30},
] as const

export type StatusFilter = 'all' | 'pending' | 'resolved'
