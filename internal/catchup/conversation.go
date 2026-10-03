package catchup

import (
	"fmt"
	"sync"
	"time"
)

const bufferSize = 50

type Message struct {
	ID        string
	Author    string
	Content   string
	Timestamp time.Time
	Mentions  []string // user IDs mentioned in this message

	AuthorIsBot   bool
	HasAttachment bool   // image/GIF/embed with no meaningful text content
	ReplyToID     string // message_reference.message_id, if this is a reply; empty otherwise
}

func (m Message) mentions(userID string) bool {
	for _, id := range m.Mentions {
		if id == userID {
			return true
		}
	}
	return false
}

type Conversation struct {
	Server  string
	Channel string
	Opened  time.Time
	// Closed is only set when loaded back from storage (loadConversationByID);
	// a conversation still being captured live isn't closed yet, so it's
	// left at its zero value there.
	Closed   time.Time
	Messages []Message

	// GuildID/ChannelID are Discord's own snowflake ids (not the
	// human-readable Server/Channel names), needed to build the
	// discord.com/channels/GUILD_ID/CHANNEL_ID/MESSAGE_ID deep link.
	GuildID   string
	ChannelID string

	// MentionMessageIDs holds, in order, the IDs of every message in this
	// conversation that mentioned the user (the one that opened it, plus
	// any further ones before it closed).
	MentionMessageIDs []string

	// DBID is the conversations table row id once persisted at least once
	// (0 until then). savedMentionCount is how many of MentionMessageIDs
	// have already been written, so a merged/reopened conversation only
	// inserts the new ones on its next save instead of duplicating rows.
	DBID              int64
	savedMentionCount int
}

// ChannelMonitor tracks a rolling buffer of recent messages for one channel
// and groups messages into a Conversation once one of them mentions the
// user, closing it after a period without new activity. If a new mention
// arrives within mergeWindow of the previous conversation closing (same
// server+channel), it's treated as a continuation of that same
// conversation instead of a new one.
type ChannelMonitor struct {
	server, channel    string
	guildID, channelID string
	myUserID           string
	inactivity         time.Duration
	mergeWindow        time.Duration
	// ignoreBots, when true, means a message from a bot never counts as a
	// mention that opens/extends a conversation here, even if it @s the
	// user — it can still show up as context inside an already-open
	// conversation via FilterContext's own bot handling.
	ignoreBots bool

	// onClose, if set, runs after a conversation is printed and (re)closed,
	// used to persist it without conversation.go depending on the database
	// package.
	OnClose func(*Conversation)

	mu           sync.Mutex
	buffer       []Message
	active       *Conversation
	timer        *time.Timer
	lastClosed   *Conversation
	lastClosedAt time.Time
}

func NewChannelMonitor(server, channel, guildID, channelID, myUserID string, inactivity, mergeWindow time.Duration, ignoreBots bool) *ChannelMonitor {
	return &ChannelMonitor{
		server:      server,
		channel:     channel,
		guildID:     guildID,
		channelID:   channelID,
		myUserID:    myUserID,
		inactivity:  inactivity,
		mergeWindow: mergeWindow,
		ignoreBots:  ignoreBots,
	}
}

func (m *ChannelMonitor) HandleMessage(msg Message) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.buffer = append(m.buffer, msg)
	if len(m.buffer) > bufferSize {
		m.buffer = m.buffer[len(m.buffer)-bufferSize:]
	}

	mentioned := msg.mentions(m.myUserID) && !(m.ignoreBots && msg.AuthorIsBot)

	if m.active != nil {
		m.active.Messages = append(m.active.Messages, msg)
		if mentioned {
			m.active.MentionMessageIDs = append(m.active.MentionMessageIDs, msg.ID)
		}
		m.resetTimerLocked()
		return
	}

	if mentioned {
		if m.lastClosed != nil && time.Since(m.lastClosedAt) < m.mergeWindow {
			fmt.Printf("(retomando conversa anterior em %s — %s desde o fechamento)\n",
				m.channel, time.Since(m.lastClosedAt).Round(time.Second))
			m.active = m.lastClosed
			m.lastClosed = nil
			m.active.Messages = append(m.active.Messages, msg)
			m.active.MentionMessageIDs = append(m.active.MentionMessageIDs, msg.ID)
		} else {
			m.active = &Conversation{
				Server:            m.server,
				Channel:           m.channel,
				GuildID:           m.guildID,
				ChannelID:         m.channelID,
				Opened:            time.Now(),
				Messages:          append([]Message{}, m.buffer...),
				MentionMessageIDs: []string{msg.ID},
			}
		}
		m.resetTimerLocked()
	}
}

// resetTimerLocked must be called with mu held.
func (m *ChannelMonitor) resetTimerLocked() {
	if m.timer != nil {
		m.timer.Stop()
	}
	m.timer = time.AfterFunc(m.inactivity, m.closeConversation)
}

func (m *ChannelMonitor) closeConversation() {
	m.mu.Lock()
	conv := m.active
	m.active = nil
	m.timer = nil
	m.mu.Unlock()

	if conv == nil {
		return
	}
	printConversationClosed(conv)
	printFilteredContext(conv)
	if m.OnClose != nil {
		m.OnClose(conv)
	}

	m.mu.Lock()
	m.lastClosed = conv
	m.lastClosedAt = time.Now()
	m.mu.Unlock()
}

func printConversationClosed(conv *Conversation) {
	fmt.Println()
	fmt.Println("CONVERSATION CLOSED")
	fmt.Println()
	fmt.Printf("Servidor: %s\n", conv.Server)
	fmt.Printf("Canal: %s\n", conv.Channel)
	fmt.Println()
	fmt.Println("Contexto:")
	fmt.Println()
	for _, msg := range conv.Messages {
		fmt.Printf("%s: %s\n", msg.Author, msg.Content)
	}
}
