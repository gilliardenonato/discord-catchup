package catchup

import (
	"database/sql"
	"fmt"
	"time"
)

// CatchupService is the business-logic boundary the Wails/React UI binds
// to. Every function here must work correctly from a plain CLI call, with
// no knowledge of how (or whether) the result gets rendered.
type CatchupService struct {
	db     *sql.DB
	dbPath string
}

// DefaultDBPath is the catchup.db filename every entry point (the CLI
// listener and the Wails app) uses unless told otherwise.
const DefaultDBPath = "catchup.db"

func NewCatchupService(db *sql.DB, dbPath string) *CatchupService {
	return &CatchupService{db: db, dbPath: dbPath}
}

// CatchupItem is one row of "what did I miss" — the shape the UI will
// eventually list per time window (2h/6h/12h/24h).
type CatchupItem struct {
	ConversationID int64     `json:"conversationId"`
	Server         string    `json:"server"`
	Channel        string    `json:"channel"`
	Opened         time.Time `json:"opened"`
	Title          string    `json:"title"`
	Summary        string    `json:"summary"`
	Status         string    `json:"status"` // action | follow | resolved | unavailable
	Action         string    `json:"action"`
	Priority       string    `json:"priority"`
	Cached         bool      `json:"cached"`
	ManualOverride bool      `json:"manualOverride"` // true if a person, not the AI, set Status
	Error          string    `json:"error,omitempty"`
}

// GetCatchup lists conversations from the last `hours` hours, summarizing
// each one (reusing the cache whenever the content hasn't changed).
// A conversation that can't be summarized (no linked transcript, or the AI
// call failed) still comes back as an item — with Status "unavailable" and
// Error explaining why — instead of silently disappearing from the list.
func (s *CatchupService) GetCatchup(hours int) ([]CatchupItem, error) {
	entries, err := catchupConversations(s.db, hours)
	if err != nil {
		return nil, err
	}
	return s.buildItems(entries)
}

// GetCatchupRange is GetCatchup's counterpart for a specific calendar range
// (the UI's "Personalizado" date picker) instead of "last N hours from
// now". fromDate/toDate are "YYYY-MM-DD"; the range is inclusive of the
// whole toDate day.
func (s *CatchupService) GetCatchupRange(fromDate, toDate string) ([]CatchupItem, error) {
	from, err := time.Parse("2006-01-02", fromDate)
	if err != nil {
		return nil, fmt.Errorf("data inicial inválida (%q): %w", fromDate, err)
	}
	to, err := time.Parse("2006-01-02", toDate)
	if err != nil {
		return nil, fmt.Errorf("data final inválida (%q): %w", toDate, err)
	}
	to = to.Add(24*time.Hour - time.Second) // make the end date inclusive

	entries, err := catchupConversationsRange(s.db, from, to)
	if err != nil {
		return nil, err
	}
	return s.buildItems(entries)
}

// GetCatchupItem builds the CatchupItem for one specific conversation,
// reusing the same load/filter/cache/summarize/override pipeline as
// GetCatchup — used right after a conversation closes to decide whether it
// needs a desktop notification, without waiting for the user to open the
// catchup list themselves.
func (s *CatchupService) GetCatchupItem(conversationID int64) (CatchupItem, error) {
	row, err := loadConversationRow(s.db, conversationID)
	if err != nil {
		return CatchupItem{}, err
	}
	entry := catchupEntry{ID: conversationID, Server: row.Server, Channel: row.Channel, Opened: row.Opened}
	items, err := s.buildItems([]catchupEntry{entry})
	if err != nil {
		return CatchupItem{}, err
	}
	return items[0], nil
}

// buildItems is GetCatchup/GetCatchupRange's shared per-conversation work:
// load, filter, cache-or-summarize, apply any manual override.
func (s *CatchupService) buildItems(entries []catchupEntry) ([]CatchupItem, error) {
	items := make([]CatchupItem, 0, len(entries))
	for _, e := range entries {
		item := CatchupItem{
			ConversationID: e.ID,
			Server:         e.Server,
			Channel:        e.Channel,
			Opened:         e.Opened,
			Status:         "unavailable",
		}

		conv, err := loadConversation(s.db, e)
		if err != nil {
			item.Error = fmt.Sprintf("erro carregando conversa: %v", err)
			items = append(items, item)
			continue
		}

		filtered := FilterContext(conv)
		if len(filtered) == 0 {
			item.Error = "sem conteúdo suficiente pra resumir"
			items = append(items, item)
			continue
		}

		hash := contentHash(filtered)
		summary, cached, err := loadCachedSummary(s.db, e.ID, hash)
		if err != nil {
			item.Error = fmt.Sprintf("erro lendo cache: %v", err)
			items = append(items, item)
			continue
		}
		if !cached {
			summary, err = summarizeConversation(filtered)
			if err != nil {
				item.Error = fmt.Sprintf("erro resumindo com IA: %v", err)
				items = append(items, item)
				continue
			}
			if err := saveSummary(s.db, e.ID, hash, summary); err != nil {
				item.Error = fmt.Sprintf("erro salvando resumo no cache: %v", err)
			}
		}

		item.Title = summary.Title
		item.Summary = summary.Summary
		item.Status = summary.Status
		item.Action = summary.Action
		item.Priority = summary.Priority
		item.Cached = cached

		if override, ok, err := loadManualOverride(s.db, e.ID); err == nil && ok && override.ContentHash == hash {
			item.Status = override.Status
			item.Action = ""
			item.ManualOverride = true
		}

		items = append(items, item)
	}
	return items, nil
}

// MarkResolved records that the user, not the AI, considers this
// conversation resolved. It's tied to the conversation's current content
// hash, so if the conversation later reopens (merge) with new messages,
// the override no longer matches and GetCatchup falls back to whatever
// the AI actually says about the updated content.
func (s *CatchupService) MarkResolved(conversationID int64) error {
	conv, err := loadConversationByID(s.db, conversationID)
	if err != nil {
		return err
	}
	filtered := FilterContext(conv)
	if len(filtered) == 0 {
		return fmt.Errorf("conversa %d não tem conteúdo suficiente pra marcar como resolvida", conversationID)
	}
	return saveManualOverride(s.db, conversationID, contentHash(filtered), "resolved")
}

// ClearOverride removes a manual override, letting the AI's own status
// (from cache or fresh) show again.
func (s *CatchupService) ClearOverride(conversationID int64) error {
	return clearManualOverride(s.db, conversationID)
}

// ConversationDetail is the drill-down view behind one CatchupItem: the raw
// transcript, what was actually sent to the AI after filtering, and the
// cached summary if one exists yet.
type ConversationDetail struct {
	ConversationID   int64     `json:"conversationId"`
	Server           string    `json:"server"`
	Channel          string    `json:"channel"`
	Opened           time.Time `json:"opened"`
	Closed           time.Time `json:"closed"`
	Messages         []Message `json:"messages"`
	FilteredMessages []Message `json:"filteredMessages"`
	Summary          *Summary  `json:"summary,omitempty"`
}

// GetConversation returns the full detail behind a single conversation id.
func (s *CatchupService) GetConversation(id int64) (*ConversationDetail, error) {
	conv, err := loadConversationByID(s.db, id)
	if err != nil {
		return nil, err
	}
	filtered := FilterContext(conv)

	detail := &ConversationDetail{
		ConversationID:   id,
		Server:           conv.Server,
		Channel:          conv.Channel,
		Opened:           conv.Opened,
		Closed:           conv.Closed,
		Messages:         conv.Messages,
		FilteredMessages: filtered,
	}

	if len(filtered) > 0 {
		if summary, cached, err := loadCachedSummary(s.db, id, contentHash(filtered)); err == nil && cached {
			detail.Summary = &summary
		}
	}
	return detail, nil
}

// OpenConversation returns the Discord deep link straight to the message
// that triggered this conversation, so the UI can jump the user right to
// it. Older conversations captured before guild_id/channel_id started
// being persisted can't produce one: that's a real gap in old data, not a
// bug, and the error says so explicitly instead of returning a broken
// link.
//
// The link's scheme depends on CATCHUP_LINK_MODE (see LinkMode): "desktop"
// (default) uses the unofficial discord:// scheme, which Discord Desktop
// registers as its handler and opens directly to the message; "web" uses
// the official https://discord.com/channels/... link, which always opens
// in the browser (Discord Web) instead, even with Discord Desktop
// installed — Windows routes all https:// links to the default browser
// regardless of what else is installed.
func (s *CatchupService) OpenConversation(id int64) (string, error) {
	row, err := loadConversationRow(s.db, id)
	if err != nil {
		return "", err
	}
	if row.GuildID == "" || row.ChannelID == "" || row.MainMessageID == "" {
		return "", fmt.Errorf("conversa %d não tem guild_id/channel_id/message_id suficientes pra montar o link (foi capturada antes desses dados começarem a ser salvos)", id)
	}
	if LinkMode() == LinkModeWeb {
		return fmt.Sprintf("https://discord.com/channels/%s/%s/%s", row.GuildID, row.ChannelID, row.MainMessageID), nil
	}
	return fmt.Sprintf("discord://discordapp.com/channels/%s/%s/%s", row.GuildID, row.ChannelID, row.MainMessageID), nil
}

// Settings is every knob GetSettings exposes today. All of it currently
// comes from environment variables (set directly or via .env); there's no
// settings table yet.
type Settings struct {
	InactivitySeconds  int    `json:"inactivitySeconds"`
	MergeWindowSeconds int    `json:"mergeWindowSeconds"`
	OllamaHost         string `json:"ollamaHost"`
	OllamaModel        string `json:"ollamaModel"`
	DBPath             string `json:"dbPath"`
	LinkMode           string `json:"linkMode"` // "desktop" or "web" — see OpenConversation
}

// GetCustomFilters/AddCustomFilter/RemoveCustomFilter manage the user's own
// ignore-phrases, on top of the built-in filter.go list.
func (s *CatchupService) GetCustomFilters() ([]string, error) {
	return ListCustomFilters(s.db)
}

func (s *CatchupService) AddCustomFilter(phrase string) error {
	return AddCustomFilter(s.db, phrase)
}

func (s *CatchupService) RemoveCustomFilter(phrase string) error {
	return RemoveCustomFilter(s.db, phrase)
}

func (s *CatchupService) GetSettings() Settings {
	return Settings{
		InactivitySeconds:  int(InactivityFromEnv().Seconds()),
		MergeWindowSeconds: int(MergeWindowFromEnv().Seconds()),
		OllamaHost:         ollamaHost(),
		OllamaModel:        ollamaModel(),
		DBPath:             s.dbPath,
		LinkMode:           LinkMode(),
	}
}

// GetRetentionDays/SetRetentionDays and GetResourceUsage back the
// Configurações screen's retention section (item 5): how long to keep
// closed conversations, and how much local storage/memory the app is
// using right now.
func (s *CatchupService) GetRetentionDays() (int, error) {
	return GetRetentionDays(s.db)
}

func (s *CatchupService) SetRetentionDays(days int) error {
	return SetRetentionDays(s.db, days)
}

func (s *CatchupService) GetResourceUsage() ResourceUsage {
	return GetResourceUsage(s.dbPath)
}

// GetInactivitySeconds/SetInactivitySeconds and GetMergeWindowSeconds/
// SetMergeWindowSeconds let Configurações override the global timing
// instead of only via .env (0 = use the .env-based default).
func (s *CatchupService) GetInactivitySeconds() (int, error) {
	return GetInactivitySeconds(s.db)
}

func (s *CatchupService) SetInactivitySeconds(seconds int) error {
	return SetInactivitySeconds(s.db, seconds)
}

func (s *CatchupService) GetMergeWindowSeconds() (int, error) {
	return GetMergeWindowSeconds(s.db)
}

func (s *CatchupService) SetMergeWindowSeconds(seconds int) error {
	return SetMergeWindowSeconds(s.db, seconds)
}
