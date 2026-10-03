package catchup

import (
	"database/sql"
	"fmt"
	"log"
	"sync"
	"time"
)

// DiscordSession is an authenticated RPC connection: handshake done,
// AUTHENTICATE done, ready to list channels and subscribe to them.
type DiscordSession struct {
	client     *Client
	MyUserID   string
	MyUsername string
}

// Connect dials the local Discord IPC socket and authenticates, reusing a
// cached access token (and refreshing it if expired) whenever possible so
// the Discord authorization popup doesn't need to appear on every app
// launch. Falls back to the full AUTHORIZE flow, which does need the user
// to click approve once, when there's no usable cached token yet.
func Connect(db *sql.DB, clientID, clientSecret, redirectURI string) (*DiscordSession, error) {
	conn, err := DialDiscordIPC()
	if err != nil {
		return nil, fmt.Errorf("Discord não encontrado: %w", err)
	}
	client := NewClient(conn)

	if _, err := client.Handshake(clientID); err != nil {
		conn.Close()
		return nil, fmt.Errorf("handshake RPC falhou: %w", err)
	}

	accessToken, err := resolveAccessToken(db, client, clientID, clientSecret, redirectURI)
	if err != nil {
		conn.Close()
		return nil, err
	}

	authResp, err := client.Command("AUTHENTICATE", map[string]any{"access_token": accessToken}, "")
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("AUTHENTICATE falhou: %w", err)
	}
	data, _ := authResp["data"].(map[string]any)
	user, _ := data["user"].(map[string]any)
	myUserID, _ := user["id"].(string)
	myUsername, _ := user["username"].(string)
	if myUserID == "" {
		conn.Close()
		return nil, fmt.Errorf("AUTHENTICATE não retornou user.id: %+v", authResp)
	}

	return &DiscordSession{client: client, MyUserID: myUserID, MyUsername: myUsername}, nil
}

func (s *DiscordSession) Close() error {
	return s.client.Close()
}

// resolveAccessToken tries, in order: a cached token that isn't expired
// yet; refreshing an expired one; and only as a last resort, the full
// AUTHORIZE flow (which pops the Discord consent window).
func resolveAccessToken(db *sql.DB, client *Client, clientID, clientSecret, redirectURI string) (string, error) {
	if cached, ok, err := LoadDiscordToken(db); err == nil && ok {
		if time.Now().Before(cached.ExpiresAt) {
			return cached.AccessToken, nil
		}
		if refreshed, err := RefreshAccessToken(clientID, clientSecret, cached.RefreshToken); err == nil {
			if err := SaveDiscordToken(db, refreshed); err != nil {
				return "", fmt.Errorf("salvar token renovado: %w", err)
			}
			return refreshed.AccessToken, nil
		}
		// Refresh token itself expired/revoked — fall through to a full
		// AUTHORIZE below instead of failing outright.
	}

	authResp, err := client.Command("AUTHORIZE", map[string]any{
		"client_id": clientID,
		"scopes":    []string{"identify", "rpc", "messages.read"},
	}, "")
	if err != nil {
		return "", fmt.Errorf("AUTHORIZE falhou: %w", err)
	}
	authData, _ := authResp["data"].(map[string]any)
	code, _ := authData["code"].(string)
	if code == "" {
		return "", fmt.Errorf("AUTHORIZE não retornou code: %+v", authResp)
	}

	token, err := ExchangeCodeForToken(clientID, clientSecret, redirectURI, code)
	if err != nil {
		return "", fmt.Errorf("troca do code por access_token falhou: %w", err)
	}
	if err := SaveDiscordToken(db, token); err != nil {
		return "", fmt.Errorf("salvar token: %w", err)
	}
	return token.AccessToken, nil
}

// AvailableChannel is one text channel the user could choose to watch,
// returned by ListChannels for the selection screen.
type AvailableChannel struct {
	GuildID     string `json:"guildId"`
	GuildName   string `json:"guildName"`
	ChannelID   string `json:"channelId"`
	ChannelName string `json:"channelName"`
}

// ListChannels enumerates every text channel across every guild the user
// shares with this Discord application, for the channel-picker screen.
func (s *DiscordSession) ListChannels() ([]AvailableChannel, error) {
	guildsResp, err := s.client.Command("GET_GUILDS", map[string]any{}, "")
	if err != nil {
		return nil, fmt.Errorf("GET_GUILDS falhou: %w", err)
	}
	guildsData, _ := guildsResp["data"].(map[string]any)
	guilds, _ := guildsData["guilds"].([]any)

	var result []AvailableChannel
	for _, g := range guilds {
		gm, _ := g.(map[string]any)
		guildID, _ := gm["id"].(string)
		guildName, _ := gm["name"].(string)
		if guildID == "" {
			continue
		}

		channelsResp, err := s.client.Command("GET_CHANNELS", map[string]any{"guild_id": guildID}, "")
		if err != nil {
			return nil, fmt.Errorf("GET_CHANNELS falhou pra %s: %w", guildName, err)
		}
		channelsData, _ := channelsResp["data"].(map[string]any)
		channels, _ := channelsData["channels"].([]any)
		for _, c := range channels {
			cm, _ := c.(map[string]any)
			if t, _ := cm["type"].(float64); t != 0 { // 0 == GUILD_TEXT
				continue
			}
			channelID, _ := cm["id"].(string)
			channelName, _ := cm["name"].(string)
			if channelID == "" {
				continue
			}
			result = append(result, AvailableChannel{
				GuildID: guildID, GuildName: guildName,
				ChannelID: channelID, ChannelName: channelName,
			})
		}
	}
	return result, nil
}

// WatchManager subscribes to every watched channel on one shared
// connection and routes each incoming message to that channel's own
// ChannelMonitor: this is what lets the app watch several channels (even
// across different servers) at once in the background.
type WatchManager struct {
	db       *sql.DB
	session  *DiscordSession
	monitors map[string]*ChannelMonitor // keyed by channel_id

	mu       sync.RWMutex
	running  bool
	stopping bool // set by Stop, so Run's read error is treated as intentional, not a real failure
}

// Stop marks this manager as being torn down on purpose (Pause, or
// switching to a new channel selection) and closes the underlying
// connection, which is what actually makes Run's blocking read return.
// Without the flag, that same read error would look identical to Discord
// Desktop really disappearing out from under us.
func (wm *WatchManager) Stop() {
	wm.mu.Lock()
	wm.stopping = true
	wm.mu.Unlock()
	wm.session.Close()
}

// StartWatching subscribes to MESSAGE_CREATE on every given channel and
// prepares (but does not yet run) the dispatch loop — call Run to block and
// actually process incoming messages. onConversationSaved, if given, fires
// after each conversation is persisted — the Wails app uses it to push a
// "new data" event to the frontend instead of having it poll blindly.
func StartWatching(db *sql.DB, session *DiscordSession, channels []WatchedChannel, onConversationSaved func(*Conversation)) (*WatchManager, error) {
	wm := &WatchManager{db: db, session: session, monitors: make(map[string]*ChannelMonitor, len(channels))}

	defaultInactivity := InactivityFromEnv()
	if secs, err := GetInactivitySeconds(db); err == nil && secs > 0 {
		defaultInactivity = time.Duration(secs) * time.Second
	}
	defaultMergeWindow := MergeWindowFromEnv()
	if secs, err := GetMergeWindowSeconds(db); err == nil && secs > 0 {
		defaultMergeWindow = time.Duration(secs) * time.Second
	}

	for _, ch := range channels {
		if _, err := session.client.Command("SUBSCRIBE", map[string]any{"channel_id": ch.ChannelID}, "MESSAGE_CREATE"); err != nil {
			return nil, fmt.Errorf("subscribe %s/#%s falhou: %w", ch.GuildName, ch.ChannelName, err)
		}
		inactivity := defaultInactivity
		if ch.InactivitySeconds > 0 {
			inactivity = time.Duration(ch.InactivitySeconds) * time.Second
		}
		mergeWindow := defaultMergeWindow
		if ch.MergeWindowSeconds > 0 {
			mergeWindow = time.Duration(ch.MergeWindowSeconds) * time.Second
		}
		monitor := NewChannelMonitor(ch.GuildName, "#"+ch.ChannelName, ch.GuildID, ch.ChannelID, session.MyUserID, inactivity, mergeWindow, ch.IgnoreBots)
		monitor.OnClose = func(conv *Conversation) {
			if err := SaveConversation(db, conv); err != nil {
				// Best-effort: there's no UI to surface this to yet, but a
				// conversation the user was mentioned in silently failing
				// to save (disk full, file locked by another instance)
				// shouldn't vanish with zero trace.
				log.Printf("save conversation (%s/%s): %v", conv.Server, conv.Channel, err)
				return
			}
			if onConversationSaved != nil {
				onConversationSaved(conv)
			}
		}
		wm.monitors[ch.ChannelID] = monitor
	}
	return wm, nil
}

// Run blocks, reading dispatch events and routing MESSAGE_CREATE ones to
// the right channel's monitor, until the underlying connection errors out
// (e.g. Discord Desktop closes).
func (wm *WatchManager) Run() error {
	wm.mu.Lock()
	wm.running = true
	wm.mu.Unlock()
	defer func() {
		wm.mu.Lock()
		wm.running = false
		wm.mu.Unlock()
	}()

	for {
		evt, err := wm.session.client.ReadDispatch()
		if err != nil {
			wm.mu.RLock()
			stopping := wm.stopping
			wm.mu.RUnlock()
			if stopping {
				return nil
			}
			return fmt.Errorf("erro lendo eventos do Discord: %w", err)
		}
		if evtName, _ := evt["evt"].(string); evtName != "MESSAGE_CREATE" {
			continue
		}
		channelID := DispatchChannelID(evt)
		monitor, ok := wm.monitors[channelID]
		if !ok {
			continue // a message from a channel we're not watching
		}
		msg, ok := ParseMessage(evt)
		if !ok {
			continue
		}
		monitor.HandleMessage(msg)
	}
}

func (wm *WatchManager) Running() bool {
	wm.mu.RLock()
	defer wm.mu.RUnlock()
	return wm.running
}
