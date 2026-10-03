package catchup

import (
	"database/sql"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

func OpenDB(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	if err := initSchema(db); err != nil {
		db.Close()
		return nil, err
	}
	if err := loadCustomFiltersIntoCache(db); err != nil {
		db.Close()
		return nil, err
	}
	// catchup.db holds the Discord RPC access/refresh token in plain text
	// (see DiscordToken), so restrict it to the owner. Best-effort: a
	// missing/unwritable file here isn't worth failing startup over, and on
	// Windows os.Chmod only ever toggles the read-only attribute (Go's
	// stdlib doesn't touch ACLs there), so this mainly hardens the Unix
	// ports and machines with proper POSIX permissions.
	_ = os.Chmod(path, 0o600)
	return db, nil
}

func initSchema(db *sql.DB) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS messages (
			id TEXT PRIMARY KEY,
			channel TEXT NOT NULL,
			author TEXT NOT NULL,
			content TEXT NOT NULL,
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS conversations (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			server TEXT NOT NULL,
			channel TEXT NOT NULL,
			opened_at TEXT NOT NULL,
			closed_at TEXT NOT NULL,
			main_message_id TEXT NOT NULL
		)`, // guild_id/channel_id (Discord snowflakes) added via migration below
		`CREATE TABLE IF NOT EXISTS mentions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			message_id TEXT NOT NULL,
			server TEXT NOT NULL,
			channel TEXT NOT NULL,
			created_at TEXT NOT NULL,
			conversation_id INTEGER NOT NULL REFERENCES conversations(id)
		)`,
		// Links every message in a conversation back to it (not just the
		// mention ones), in insertion order, so a past conversation's full
		// transcript can be rebuilt after the program restarts, needed to
		// feed the AI summarization on demand.
		`CREATE TABLE IF NOT EXISTS conversation_messages (
			conversation_id INTEGER NOT NULL REFERENCES conversations(id),
			message_id TEXT NOT NULL,
			position INTEGER NOT NULL,
			PRIMARY KEY (conversation_id, message_id)
		)`,
		// One cached AI summary per conversation. content_hash is the
		// sha256 of the exact filtered transcript that produced it: if a
		// merged conversation gets new messages, the hash changes and the
		// cache is treated as stale instead of being trusted blindly.
		`CREATE TABLE IF NOT EXISTS summaries (
			conversation_id INTEGER PRIMARY KEY REFERENCES conversations(id),
			title TEXT NOT NULL,
			summary TEXT NOT NULL,
			status TEXT NOT NULL,
			action TEXT NOT NULL,
			priority TEXT NOT NULL,
			content_hash TEXT NOT NULL
		)`,
		// A user-set status override ("marcar como resolvido"), keyed to
		// the same content_hash the summary cache uses: if the
		// conversation reopens (merge) and its content changes, the hash
		// no longer matches and the override is treated as stale instead
		// of silently hiding a conversation that's actually back.
		`CREATE TABLE IF NOT EXISTS manual_overrides (
			conversation_id INTEGER PRIMARY KEY REFERENCES conversations(id),
			content_hash TEXT NOT NULL,
			status TEXT NOT NULL,
			created_at TEXT NOT NULL
		)`,
		// Which channels the app watches automatically in the background,
		// so it doesn't need to ask again on every launch.
		`CREATE TABLE IF NOT EXISTS watched_channels (
			guild_id TEXT NOT NULL,
			guild_name TEXT NOT NULL,
			channel_id TEXT NOT NULL,
			channel_name TEXT NOT NULL,
			PRIMARY KEY (guild_id, channel_id)
		)`,
		// Caches the RPC access/refresh token so the app can reconnect
		// automatically in the background without popping the Discord
		// authorization window on every launch. Single row (id=1).
		`CREATE TABLE IF NOT EXISTS discord_auth (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			access_token TEXT NOT NULL,
			refresh_token TEXT NOT NULL,
			expires_at TEXT NOT NULL
		)`,
		// Extra ignore-phrases the user adds themselves, on top of the
		// built-in list in filter.go.
		`CREATE TABLE IF NOT EXISTS custom_filters (
			phrase TEXT PRIMARY KEY,
			created_at TEXT NOT NULL
		)`,
		// Generic key/value store for user-editable preferences that don't
		// warrant their own table (item 5's retention_days is the first;
		// more can reuse this instead of a new column/table each time).
		`CREATE TABLE IF NOT EXISTS app_settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		)`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			return fmt.Errorf("schema: %w", err)
		}
	}

	// messages gained these columns after some catchup.db files already
	// existed in the wild; add them if missing instead of requiring a
	// fresh database (Message's filtering signals need to round-trip
	// through storage to summarize past conversations).
	migrations := []struct {
		table, column, alterSQL string
	}{
		{"messages", "author_is_bot", `ALTER TABLE messages ADD COLUMN author_is_bot INTEGER NOT NULL DEFAULT 0`},
		{"messages", "has_attachment", `ALTER TABLE messages ADD COLUMN has_attachment INTEGER NOT NULL DEFAULT 0`},
		{"messages", "reply_to_id", `ALTER TABLE messages ADD COLUMN reply_to_id TEXT NOT NULL DEFAULT ''`},
		// Needed to build the discord.com/channels/... deep link. Empty
		// for conversations captured before this migration, those just
		// can't produce a deep link (OpenConversation says so).
		{"conversations", "guild_id", `ALTER TABLE conversations ADD COLUMN guild_id TEXT NOT NULL DEFAULT ''`},
		{"conversations", "channel_id", `ALTER TABLE conversations ADD COLUMN channel_id TEXT NOT NULL DEFAULT ''`},
		// Per-channel overrides (item 3): 0/false means "use the global
		// default" for inactivity/merge window, not a real zero-second one.
		{"watched_channels", "ignore_bots", `ALTER TABLE watched_channels ADD COLUMN ignore_bots INTEGER NOT NULL DEFAULT 0`},
		{"watched_channels", "inactivity_seconds", `ALTER TABLE watched_channels ADD COLUMN inactivity_seconds INTEGER NOT NULL DEFAULT 0`},
		{"watched_channels", "merge_window_seconds", `ALTER TABLE watched_channels ADD COLUMN merge_window_seconds INTEGER NOT NULL DEFAULT 0`},
	}
	for _, m := range migrations {
		exists, err := columnExists(db, m.table, m.column)
		if err != nil {
			return fmt.Errorf("check column %s.%s: %w", m.table, m.column, err)
		}
		if exists {
			continue
		}
		if _, err := db.Exec(m.alterSQL); err != nil {
			return fmt.Errorf("migration %q: %w", m.alterSQL, err)
		}
	}
	return nil
}

// columnExists checks the schema directly via PRAGMA table_info instead of
// running the ALTER TABLE and pattern-matching the error text ("duplicate
// column name"), which is driver-specific and not a stable contract to
// depend on.
func columnExists(db *sql.DB, table, column string) (bool, error) {
	rows, err := db.Query(fmt.Sprintf(`PRAGMA table_info(%s)`, table))
	if err != nil {
		return false, err
	}
	defer rows.Close()

	for rows.Next() {
		var cid int
		var name, colType string
		var notNull, pk int
		var dfltValue any
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dfltValue, &pk); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

// saveConversation persists a closed conversation: every message it
// contains (linked to it via conversation_messages, in order), the
// conversation row itself, and one mentions row per message that mentioned
// the user while it was open. Safe to call again for the same *Conversation
// after it gets reopened/merged: it updates the existing conversation row
// (by conv.DBID) instead of inserting a duplicate, and only inserts
// mention rows that weren't saved before.
func SaveConversation(db *sql.DB, conv *Conversation) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, msg := range conv.Messages {
		if _, err := tx.Exec(
			`INSERT OR IGNORE INTO messages (id, channel, author, content, created_at, author_is_bot, has_attachment, reply_to_id)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			msg.ID, conv.Channel, msg.Author, msg.Content, msg.Timestamp.Format(time.RFC3339),
			boolToInt(msg.AuthorIsBot), boolToInt(msg.HasAttachment), msg.ReplyToID,
		); err != nil {
			return fmt.Errorf("insert message %s: %w", msg.ID, err)
		}
	}

	mainMessageID := ""
	if len(conv.MentionMessageIDs) > 0 {
		mainMessageID = conv.MentionMessageIDs[0]
	}
	// UTC, not local time: closed_at gets compared lexicographically against
	// other RFC3339 timestamps in catchupConversations/catchupConversationsRange,
	// which only sorts correctly if every stored value uses the same offset.
	closedAt := time.Now().UTC().Format(time.RFC3339)

	dbID := conv.DBID
	if dbID == 0 {
		res, err := tx.Exec(
			`INSERT INTO conversations (server, channel, opened_at, closed_at, main_message_id, guild_id, channel_id) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			conv.Server, conv.Channel, conv.Opened.Format(time.RFC3339), closedAt, mainMessageID, conv.GuildID, conv.ChannelID,
		)
		if err != nil {
			return fmt.Errorf("insert conversation: %w", err)
		}
		dbID, err = res.LastInsertId()
		if err != nil {
			return fmt.Errorf("read conversation id: %w", err)
		}
	} else {
		if _, err := tx.Exec(`UPDATE conversations SET closed_at = ? WHERE id = ?`, closedAt, dbID); err != nil {
			return fmt.Errorf("update conversation %d: %w", dbID, err)
		}
	}

	for i, msg := range conv.Messages {
		if _, err := tx.Exec(
			`INSERT OR IGNORE INTO conversation_messages (conversation_id, message_id, position) VALUES (?, ?, ?)`,
			dbID, msg.ID, i,
		); err != nil {
			return fmt.Errorf("link message %s to conversation %d: %w", msg.ID, dbID, err)
		}
	}

	newMentions := conv.MentionMessageIDs[conv.savedMentionCount:]
	for _, messageID := range newMentions {
		if _, err := tx.Exec(
			`INSERT INTO mentions (message_id, server, channel, created_at, conversation_id) VALUES (?, ?, ?, ?, ?)`,
			messageID, conv.Server, conv.Channel, closedAt, dbID,
		); err != nil {
			return fmt.Errorf("insert mention for message %s: %w", messageID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	conv.DBID = dbID
	conv.savedMentionCount = len(conv.MentionMessageIDs)
	return nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// catchupEntry is one row from a --hours query: enough to display it and to
// load its full transcript on demand for AI summarization.
type catchupEntry struct {
	ID      int64
	Server  string
	Channel string
	Opened  time.Time
}

// maxCatchupEntries caps how many conversations a single GetCatchup/
// GetCatchupRange call will load and summarize. Both queries already sort
// by closed_at DESC, so this just keeps the most recent ones; without it,
// a wide "Personalizado" range (or years of accumulated history) could
// queue up an unbounded, strictly sequential run of AI summarization
// calls and hang the UI for a very long time.
const maxCatchupEntries = 200

func catchupConversations(db *sql.DB, hours int) ([]catchupEntry, error) {
	// Filtered by closed_at (last activity), not opened_at, so a
	// long-running merged conversation still shows up while it's recently
	// active even if it first opened outside the window. UTC to match how
	// closed_at itself is stored (see SaveConversation).
	cutoff := time.Now().UTC().Add(-time.Duration(hours) * time.Hour).Format(time.RFC3339)
	rows, err := db.Query(
		`SELECT id, server, channel, opened_at FROM conversations WHERE closed_at >= ? ORDER BY closed_at DESC LIMIT ?`,
		cutoff, maxCatchupEntries,
	)
	if err != nil {
		return nil, fmt.Errorf("query conversations: %w", err)
	}
	defer rows.Close()
	return scanCatchupEntries(rows)
}

// catchupConversationsRange is catchupConversations' counterpart for the
// "Personalizado" date-range picker: a specific [from, to] window instead
// of "the last N hours from now".
func catchupConversationsRange(db *sql.DB, from, to time.Time) ([]catchupEntry, error) {
	// .UTC() to match how closed_at itself is stored (see SaveConversation),
	// regardless of what offset the caller's from/to happen to carry.
	rows, err := db.Query(
		`SELECT id, server, channel, opened_at FROM conversations WHERE closed_at >= ? AND closed_at <= ? ORDER BY closed_at DESC LIMIT ?`,
		from.UTC().Format(time.RFC3339), to.UTC().Format(time.RFC3339), maxCatchupEntries,
	)
	if err != nil {
		return nil, fmt.Errorf("query conversations by range: %w", err)
	}
	defer rows.Close()
	return scanCatchupEntries(rows)
}

func scanCatchupEntries(rows *sql.Rows) ([]catchupEntry, error) {
	var entries []catchupEntry
	for rows.Next() {
		var e catchupEntry
		var openedAt string
		if err := rows.Scan(&e.ID, &e.Server, &e.Channel, &openedAt); err != nil {
			return nil, fmt.Errorf("scan conversation row: %w", err)
		}
		e.Opened, _ = time.Parse(time.RFC3339, openedAt)
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

// loadConversation rebuilds a *Conversation (messages in order + which ones
// were mentions) from storage, well enough to run FilterContext and feed it
// to the AI — used when summarizing on demand, potentially long after the
// program that captured it has exited.
func loadConversation(db *sql.DB, entry catchupEntry) (*Conversation, error) {
	messages, mentionIDs, err := loadConversationTranscript(db, entry.ID)
	if err != nil {
		return nil, err
	}
	return &Conversation{
		Server:            entry.Server,
		Channel:           entry.Channel,
		Opened:            entry.Opened,
		Messages:          messages,
		MentionMessageIDs: mentionIDs,
		DBID:              entry.ID,
	}, nil
}

// conversationRow is one full row from the conversations table, used by
// GetConversation to look up a single conversation by id directly instead
// of through a --hours listing.
type conversationRow struct {
	ID            int64
	Server        string
	Channel       string
	Opened        time.Time
	Closed        time.Time
	MainMessageID string
	GuildID       string
	ChannelID     string
}

func loadConversationRow(db *sql.DB, id int64) (conversationRow, error) {
	var row conversationRow
	row.ID = id
	var openedAt, closedAt string
	err := db.QueryRow(
		`SELECT server, channel, opened_at, closed_at, main_message_id, guild_id, channel_id FROM conversations WHERE id = ?`,
		id,
	).Scan(&row.Server, &row.Channel, &openedAt, &closedAt, &row.MainMessageID, &row.GuildID, &row.ChannelID)
	if err != nil {
		return conversationRow{}, fmt.Errorf("load conversation %d: %w", id, err)
	}
	row.Opened, _ = time.Parse(time.RFC3339, openedAt)
	row.Closed, _ = time.Parse(time.RFC3339, closedAt)
	return row, nil
}

// loadConversationByID is loadConversation's counterpart for when only the
// conversation id is known (e.g. GetConversation(id) from the future UI),
// rather than a row already fetched by catchupConversations.
func loadConversationByID(db *sql.DB, id int64) (*Conversation, error) {
	row, err := loadConversationRow(db, id)
	if err != nil {
		return nil, err
	}
	messages, mentionIDs, err := loadConversationTranscript(db, id)
	if err != nil {
		return nil, err
	}
	return &Conversation{
		Server:            row.Server,
		Channel:           row.Channel,
		GuildID:           row.GuildID,
		ChannelID:         row.ChannelID,
		Opened:            row.Opened,
		Closed:            row.Closed,
		Messages:          messages,
		MentionMessageIDs: mentionIDs,
		DBID:              id,
	}, nil
}

func loadConversationTranscript(db *sql.DB, conversationID int64) ([]Message, []string, error) {
	rows, err := db.Query(
		`SELECT m.id, m.author, m.content, m.created_at, m.author_is_bot, m.has_attachment, m.reply_to_id
		 FROM conversation_messages cm
		 JOIN messages m ON m.id = cm.message_id
		 WHERE cm.conversation_id = ?
		 ORDER BY cm.position ASC`,
		conversationID,
	)
	if err != nil {
		return nil, nil, fmt.Errorf("load messages for conversation %d: %w", conversationID, err)
	}
	defer rows.Close()

	var messages []Message
	for rows.Next() {
		var msg Message
		var createdAt string
		var authorIsBot, hasAttachment int
		if err := rows.Scan(&msg.ID, &msg.Author, &msg.Content, &createdAt, &authorIsBot, &hasAttachment, &msg.ReplyToID); err != nil {
			return nil, nil, fmt.Errorf("scan message row: %w", err)
		}
		msg.Timestamp, _ = time.Parse(time.RFC3339, createdAt)
		msg.AuthorIsBot = authorIsBot != 0
		msg.HasAttachment = hasAttachment != 0
		messages = append(messages, msg)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	mentionRows, err := db.Query(
		`SELECT message_id FROM mentions WHERE conversation_id = ? ORDER BY id ASC`,
		conversationID,
	)
	if err != nil {
		return nil, nil, fmt.Errorf("load mentions for conversation %d: %w", conversationID, err)
	}
	defer mentionRows.Close()

	var mentionIDs []string
	for mentionRows.Next() {
		var id string
		if err := mentionRows.Scan(&id); err != nil {
			return nil, nil, fmt.Errorf("scan mention row: %w", err)
		}
		mentionIDs = append(mentionIDs, id)
	}
	if err := mentionRows.Err(); err != nil {
		return nil, nil, err
	}

	return messages, mentionIDs, nil
}

// loadCachedSummary returns a previously saved summary for this
// conversation, but only if it was computed from the exact same filtered
// content (hash match). Otherwise the cache is stale (new messages got
// merged in since) and the caller should re-summarize.
func loadCachedSummary(db *sql.DB, conversationID int64, hash string) (Summary, bool, error) {
	var s Summary
	var storedHash string
	err := db.QueryRow(
		`SELECT title, summary, status, action, priority, content_hash FROM summaries WHERE conversation_id = ?`,
		conversationID,
	).Scan(&s.Title, &s.Summary, &s.Status, &s.Action, &s.Priority, &storedHash)
	if err == sql.ErrNoRows {
		return Summary{}, false, nil
	}
	if err != nil {
		return Summary{}, false, fmt.Errorf("load cached summary for conversation %d: %w", conversationID, err)
	}
	if storedHash != hash {
		return Summary{}, false, nil
	}
	return s, true, nil
}

func saveSummary(db *sql.DB, conversationID int64, hash string, s Summary) error {
	_, err := db.Exec(
		`INSERT INTO summaries (conversation_id, title, summary, status, action, priority, content_hash)
		 VALUES (?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT (conversation_id) DO UPDATE SET
			title = excluded.title,
			summary = excluded.summary,
			status = excluded.status,
			action = excluded.action,
			priority = excluded.priority,
			content_hash = excluded.content_hash`,
		conversationID, s.Title, s.Summary, s.Status, s.Action, s.Priority, hash,
	)
	if err != nil {
		return fmt.Errorf("save summary for conversation %d: %w", conversationID, err)
	}
	return nil
}

// WatchedChannel is one channel the app watches automatically for
// mentions in the background, persisted so the choice survives restarts,
// and the app never needs an interactive terminal prompt again.
//
// InactivitySeconds/MergeWindowSeconds are per-channel overrides on top of
// the global defaults (InactivityFromEnv/MergeWindowFromEnv); 0 means "use
// the global default" rather than a real zero-second window.
type WatchedChannel struct {
	GuildID            string `json:"guildId"`
	GuildName          string `json:"guildName"`
	ChannelID          string `json:"channelId"`
	ChannelName        string `json:"channelName"`
	IgnoreBots         bool   `json:"ignoreBots"`
	InactivitySeconds  int    `json:"inactivitySeconds"`
	MergeWindowSeconds int    `json:"mergeWindowSeconds"`
}

func GetWatchedChannels(db *sql.DB) ([]WatchedChannel, error) {
	rows, err := db.Query(
		`SELECT guild_id, guild_name, channel_id, channel_name, ignore_bots, inactivity_seconds, merge_window_seconds
		 FROM watched_channels ORDER BY guild_name, channel_name`,
	)
	if err != nil {
		return nil, fmt.Errorf("query watched_channels: %w", err)
	}
	defer rows.Close()

	var channels []WatchedChannel
	for rows.Next() {
		var c WatchedChannel
		var ignoreBots int
		if err := rows.Scan(&c.GuildID, &c.GuildName, &c.ChannelID, &c.ChannelName, &ignoreBots, &c.InactivitySeconds, &c.MergeWindowSeconds); err != nil {
			return nil, fmt.Errorf("scan watched_channels row: %w", err)
		}
		c.IgnoreBots = ignoreBots != 0
		channels = append(channels, c)
	}
	return channels, rows.Err()
}

// SetWatchedChannels replaces the entire watch list with the given one.
func SetWatchedChannels(db *sql.DB, channels []WatchedChannel) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM watched_channels`); err != nil {
		return fmt.Errorf("clear watched_channels: %w", err)
	}
	for _, c := range channels {
		if _, err := tx.Exec(
			`INSERT INTO watched_channels (guild_id, guild_name, channel_id, channel_name, ignore_bots, inactivity_seconds, merge_window_seconds)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			c.GuildID, c.GuildName, c.ChannelID, c.ChannelName, boolToInt(c.IgnoreBots), c.InactivitySeconds, c.MergeWindowSeconds,
		); err != nil {
			return fmt.Errorf("insert watched channel %s/%s: %w", c.GuildID, c.ChannelID, err)
		}
	}
	return tx.Commit()
}

// DiscordToken is the cached RPC access/refresh token, so the app can
// reconnect in the background without popping the Discord authorization
// window on every launch.
type DiscordToken struct {
	AccessToken  string
	RefreshToken string
	ExpiresAt    time.Time
}

func LoadDiscordToken(db *sql.DB) (DiscordToken, bool, error) {
	var t DiscordToken
	var expiresAt string
	err := db.QueryRow(`SELECT access_token, refresh_token, expires_at FROM discord_auth WHERE id = 1`).
		Scan(&t.AccessToken, &t.RefreshToken, &expiresAt)
	if err == sql.ErrNoRows {
		return DiscordToken{}, false, nil
	}
	if err != nil {
		return DiscordToken{}, false, fmt.Errorf("load discord_auth: %w", err)
	}
	t.ExpiresAt, _ = time.Parse(time.RFC3339, expiresAt)
	return t, true, nil
}

func SaveDiscordToken(db *sql.DB, t DiscordToken) error {
	_, err := db.Exec(
		`INSERT INTO discord_auth (id, access_token, refresh_token, expires_at) VALUES (1, ?, ?, ?)
		 ON CONFLICT (id) DO UPDATE SET
			access_token = excluded.access_token,
			refresh_token = excluded.refresh_token,
			expires_at = excluded.expires_at`,
		t.AccessToken, t.RefreshToken, t.ExpiresAt.Format(time.RFC3339),
	)
	if err != nil {
		return fmt.Errorf("save discord_auth: %w", err)
	}
	return nil
}

// ManualOverride is a user-set "marcar como resolvido" for one
// conversation, valid only as long as its content hasn't changed since
// (ContentHash matches the current filtered-context hash).
type ManualOverride struct {
	ContentHash string
	Status      string
}

func loadManualOverride(db *sql.DB, conversationID int64) (ManualOverride, bool, error) {
	var o ManualOverride
	err := db.QueryRow(
		`SELECT content_hash, status FROM manual_overrides WHERE conversation_id = ?`,
		conversationID,
	).Scan(&o.ContentHash, &o.Status)
	if err == sql.ErrNoRows {
		return ManualOverride{}, false, nil
	}
	if err != nil {
		return ManualOverride{}, false, fmt.Errorf("load manual override for conversation %d: %w", conversationID, err)
	}
	return o, true, nil
}

func saveManualOverride(db *sql.DB, conversationID int64, contentHash, status string) error {
	_, err := db.Exec(
		`INSERT INTO manual_overrides (conversation_id, content_hash, status, created_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT (conversation_id) DO UPDATE SET
			content_hash = excluded.content_hash,
			status = excluded.status,
			created_at = excluded.created_at`,
		conversationID, contentHash, status, time.Now().Format(time.RFC3339),
	)
	if err != nil {
		return fmt.Errorf("save manual override for conversation %d: %w", conversationID, err)
	}
	return nil
}

func clearManualOverride(db *sql.DB, conversationID int64) error {
	if _, err := db.Exec(`DELETE FROM manual_overrides WHERE conversation_id = ?`, conversationID); err != nil {
		return fmt.Errorf("clear manual override for conversation %d: %w", conversationID, err)
	}
	return nil
}

// ListCustomFilters returns the user's own added ignore-phrases, in
// insertion order, for the settings screen to display.
func ListCustomFilters(db *sql.DB) ([]string, error) {
	rows, err := db.Query(`SELECT phrase FROM custom_filters ORDER BY created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("list custom filters: %w", err)
	}
	defer rows.Close()

	var phrases []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, fmt.Errorf("scan custom filter row: %w", err)
		}
		phrases = append(phrases, p)
	}
	return phrases, rows.Err()
}

// AddCustomFilter saves a new ignore-phrase and refreshes the in-memory
// cache filter.go actually checks messages against.
func AddCustomFilter(db *sql.DB, phrase string) error {
	phrase = strings.ToLower(strings.TrimSpace(phrase))
	if phrase == "" {
		return fmt.Errorf("frase vazia")
	}
	if _, err := db.Exec(
		`INSERT OR IGNORE INTO custom_filters (phrase, created_at) VALUES (?, ?)`,
		phrase, time.Now().Format(time.RFC3339),
	); err != nil {
		return fmt.Errorf("add custom filter: %w", err)
	}
	return loadCustomFiltersIntoCache(db)
}

// RemoveCustomFilter deletes an ignore-phrase and refreshes the cache.
func RemoveCustomFilter(db *sql.DB, phrase string) error {
	phrase = strings.ToLower(strings.TrimSpace(phrase))
	if _, err := db.Exec(`DELETE FROM custom_filters WHERE phrase = ?`, phrase); err != nil {
		return fmt.Errorf("remove custom filter: %w", err)
	}
	return loadCustomFiltersIntoCache(db)
}

func loadCustomFiltersIntoCache(db *sql.DB) error {
	phrases, err := ListCustomFilters(db)
	if err != nil {
		return err
	}
	SetCustomFilters(phrases)
	return nil
}

// getIntSetting/setIntSetting back every int-valued entry in app_settings
// (retention_days, and now the inactivity/merge overrides below) — one
// place for the read/parse/write shape instead of repeating it per key.
func getIntSetting(db *sql.DB, key string, fallback int) (int, error) {
	var value string
	err := db.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, key).Scan(&value)
	if err == sql.ErrNoRows {
		return fallback, nil
	}
	if err != nil {
		return fallback, fmt.Errorf("load %s: %w", key, err)
	}
	n, err := strconv.Atoi(value)
	if err != nil {
		return fallback, fmt.Errorf("parse %s %q: %w", key, value, err)
	}
	return n, nil
}

func setIntSetting(db *sql.DB, key string, value int) error {
	_, err := db.Exec(
		`INSERT INTO app_settings (key, value) VALUES (?, ?)
		 ON CONFLICT (key) DO UPDATE SET value = excluded.value`,
		key, strconv.Itoa(value),
	)
	if err != nil {
		return fmt.Errorf("save %s: %w", key, err)
	}
	return nil
}

// GetRetentionDays/SetRetentionDays (item 5): how many days of closed
// conversations to keep before CleanupOldData deletes the rest. 0, the
// default, means "keep forever" — no automatic cleanup runs.
func GetRetentionDays(db *sql.DB) (int, error) {
	return getIntSetting(db, "retention_days", 0)
}

func SetRetentionDays(db *sql.DB, days int) error {
	if days < 0 {
		days = 0
	}
	return setIntSetting(db, "retention_days", days)
}

// GetInactivitySeconds/SetInactivitySeconds and GetMergeWindowSeconds/
// SetMergeWindowSeconds let Configurações override the global inactivity/
// merge window instead of only via .env. 0 (the default) means "use
// InactivityFromEnv/MergeWindowFromEnv" — see StartWatching. A change only
// takes effect on the next reconnect (Pausar/Retomar, or app restart), same
// as any other watch setting.
func GetInactivitySeconds(db *sql.DB) (int, error) {
	return getIntSetting(db, "inactivity_seconds", 0)
}

func SetInactivitySeconds(db *sql.DB, seconds int) error {
	if seconds < 0 {
		seconds = 0
	}
	return setIntSetting(db, "inactivity_seconds", seconds)
}

func GetMergeWindowSeconds(db *sql.DB) (int, error) {
	return getIntSetting(db, "merge_window_seconds", 0)
}

func SetMergeWindowSeconds(db *sql.DB, seconds int) error {
	if seconds < 0 {
		seconds = 0
	}
	return setIntSetting(db, "merge_window_seconds", seconds)
}

// CleanupOldData deletes conversations (and everything that references
// them: links, mentions, overrides, cached summaries) whose closed_at is
// older than retentionDays, then removes any message left with no
// conversation_messages link pointing at it. A no-op when retentionDays is
// 0 (retention disabled) — the default.
func CleanupOldData(db *sql.DB, retentionDays int) error {
	if retentionDays <= 0 {
		return nil
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -retentionDays).Format(time.RFC3339)

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	rows, err := tx.Query(`SELECT id FROM conversations WHERE closed_at < ?`, cutoff)
	if err != nil {
		return fmt.Errorf("query old conversations: %w", err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	for _, id := range ids {
		for _, stmt := range []string{
			`DELETE FROM conversation_messages WHERE conversation_id = ?`,
			`DELETE FROM mentions WHERE conversation_id = ?`,
			`DELETE FROM manual_overrides WHERE conversation_id = ?`,
			`DELETE FROM summaries WHERE conversation_id = ?`,
			`DELETE FROM conversations WHERE id = ?`,
		} {
			if _, err := tx.Exec(stmt, id); err != nil {
				return fmt.Errorf("cleanup conversation %d: %w", id, err)
			}
		}
	}

	if len(ids) > 0 {
		if _, err := tx.Exec(`DELETE FROM messages WHERE id NOT IN (SELECT message_id FROM conversation_messages)`); err != nil {
			return fmt.Errorf("cleanup orphaned messages: %w", err)
		}
	}

	return tx.Commit()
}
