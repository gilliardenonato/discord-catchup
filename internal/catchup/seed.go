package catchup

import (
	"database/sql"
	"fmt"
	"time"
)

// FakeRecordMarker prefixes every title SeedFakeData inserts, so it's
// obvious at a glance in the UI which cards are test data, not real
// conversations — and so RemoveFakeData knows exactly what it's safe to
// delete afterwards.
const FakeRecordMarker = "[TESTE FAKE] "

// fakeConversation describes one synthetic conversation for SeedFakeData —
// enough to exercise the period dropdown/date-range picker, the status
// filter, and the search field all at once.
type fakeConversation struct {
	server, channel string
	closedAgo       time.Duration // how long ago it "happened", relative to now
	status          string        // action | follow | resolved
	title, summary  string
	body            []string // synthetic message lines, substantive enough to survive FilterContext
	manualOverride  bool     // if true, force a "resolved" manual override on top of `status`
}

var fakeConversations = []fakeConversation{
	{
		server: "Servidor Teste A", channel: "geral",
		closedAgo: 2 * time.Hour, status: "action",
		title:   FakeRecordMarker + "Preciso de aprovação urgente",
		summary: "João pediu pra você aprovar o PR #42 antes de sexta-feira.",
		body:    []string{"Pessoal, alguém pode aprovar o PR #42? Preciso disso pronto até sexta."},
	},
	{
		server: "Servidor Teste A", channel: "duvidas",
		closedAgo: 5 * time.Hour, status: "follow",
		title:   FakeRecordMarker + "Acompanhar resposta do cliente",
		summary: "Cliente ainda não respondeu sobre o orçamento enviado ontem.",
		body:    []string{"Mandei o orçamento pro cliente ontem, vamos ver se ele responde até amanhã."},
	},
	{
		server: "Servidor Teste B", channel: "bugs",
		closedAgo: 3 * time.Hour, status: "resolved",
		title:   FakeRecordMarker + "Bug do login já corrigido",
		summary: "O bug que impedia login com Google foi corrigido e publicado.",
		body:    []string{"Consegui corrigir o bug do login com Google, já subi a correção pra produção."},
	},
	{
		server: "Servidor Teste B", channel: "bugs",
		closedAgo: 1 * time.Hour, status: "action",
		title:          FakeRecordMarker + "Chamado marcado manualmente como resolvido",
		summary:        "A IA ainda acha que isso precisa de ação, mas foi resolvido manualmente pra testar o override.",
		body:           []string{"Esse aqui fica marcado como resolvido na mão, mesmo a IA achando que ainda precisa de ação."},
		manualOverride: true,
	},
	{
		server: "Servidor Teste C", channel: "random",
		closedAgo: 10 * 24 * time.Hour, status: "follow",
		title:   FakeRecordMarker + "Conversa de 10 dias atrás",
		summary: "Aparece só nos períodos de 30 dias ou num intervalo personalizado que cubra essa data.",
		body:    []string{"Essa conversa aconteceu faz 10 dias, serve pra testar o filtro de período."},
	},
	{
		server: "Servidor Teste D", channel: "arquivo",
		closedAgo: 45 * 24 * time.Hour, status: "resolved",
		title:   FakeRecordMarker + "Conversa antiga de 45 dias atrás",
		summary: "Só aparece escolhendo um intervalo personalizado que cubra essa data — nenhum preset chega tão longe.",
		body:    []string{"Essa conversa é bem antiga, só dá pra achar com o seletor de datas personalizado."},
	},
	{
		server: "Servidor Teste A", channel: "geral",
		closedAgo: 30 * time.Minute, status: "action",
		title:   FakeRecordMarker + "Combinar entrega de abacaxi para a reunião",
		summary: "Ainda falta combinar quem leva o abacaxi pra reunião de amanhã.",
		body:    []string{"Alguém pode confirmar quem vai levar o abacaxi pra reunião de amanhã?"},
	},
}

// SeedFakeData inserts a handful of clearly-marked fake conversations
// spanning different ages (30min to 45 days ago), statuses (action / follow
// / resolved / manual override), servers and channels — enough to exercise
// the period dropdown, the "Personalizado" date-range picker, the status
// filter, and the search field without needing to wait for real Discord
// activity. Every title starts with FakeRecordMarker so it's obvious in the
// UI, and RemoveFakeData can clean them up by that same marker.
func SeedFakeData(db *sql.DB) (int, error) {
	tx, err := db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	inserted := 0
	for i, fc := range fakeConversations {
		closed := time.Now().Add(-fc.closedAgo)
		opened := closed.Add(-2 * time.Minute)

		var messages []Message
		for j, line := range fc.body {
			messages = append(messages, Message{
				ID:        fmt.Sprintf("fake-%d-%d-%d", time.Now().UnixNano(), i, j),
				Author:    "Usuário Teste",
				Content:   line,
				Timestamp: opened.Add(time.Duration(j) * time.Second),
			})
		}

		res, err := tx.Exec(
			`INSERT INTO conversations (server, channel, opened_at, closed_at, main_message_id, guild_id, channel_id)
			 VALUES (?, ?, ?, ?, '', '', '')`,
			fc.server, fc.channel, opened.Format(time.RFC3339), closed.Format(time.RFC3339),
		)
		if err != nil {
			return inserted, fmt.Errorf("insert fake conversation %q: %w", fc.title, err)
		}
		convID, err := res.LastInsertId()
		if err != nil {
			return inserted, err
		}

		for pos, msg := range messages {
			if _, err := tx.Exec(
				`INSERT INTO messages (id, channel, author, content, created_at, author_is_bot, has_attachment, reply_to_id)
				 VALUES (?, ?, ?, ?, ?, 0, 0, '')`,
				msg.ID, fc.channel, msg.Author, msg.Content, msg.Timestamp.Format(time.RFC3339),
			); err != nil {
				return inserted, fmt.Errorf("insert fake message for %q: %w", fc.title, err)
			}
			if _, err := tx.Exec(
				`INSERT INTO conversation_messages (conversation_id, message_id, position) VALUES (?, ?, ?)`,
				convID, msg.ID, pos,
			); err != nil {
				return inserted, fmt.Errorf("link fake message for %q: %w", fc.title, err)
			}
		}

		filtered := FilterContext(&Conversation{Server: fc.server, Channel: fc.channel, Messages: messages})
		hash := contentHash(filtered)

		if _, err := tx.Exec(
			`INSERT INTO summaries (conversation_id, title, summary, status, action, priority, content_hash)
			 VALUES (?, ?, ?, ?, '', 'normal', ?)`,
			convID, fc.title, fc.summary, fc.status, hash,
		); err != nil {
			return inserted, fmt.Errorf("insert fake summary for %q: %w", fc.title, err)
		}

		if fc.manualOverride {
			if _, err := tx.Exec(
				`INSERT INTO manual_overrides (conversation_id, content_hash, status, created_at) VALUES (?, ?, 'resolved', ?)`,
				convID, hash, time.Now().Format(time.RFC3339),
			); err != nil {
				return inserted, fmt.Errorf("insert fake override for %q: %w", fc.title, err)
			}
		}

		inserted++
	}

	return inserted, tx.Commit()
}

// RemoveFakeData deletes every conversation (and its messages, links,
// summary, override) whose title carries FakeRecordMarker — the cleanup
// counterpart to SeedFakeData, once validation is done.
func RemoveFakeData(db *sql.DB) (int, error) {
	rows, err := db.Query(
		`SELECT conversation_id FROM summaries WHERE title LIKE ? || '%'`,
		FakeRecordMarker,
	)
	if err != nil {
		return 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()

	tx, err := db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	for _, id := range ids {
		for _, stmt := range []string{
			`DELETE FROM messages WHERE id IN (SELECT message_id FROM conversation_messages WHERE conversation_id = ?)`,
			`DELETE FROM conversation_messages WHERE conversation_id = ?`,
			`DELETE FROM mentions WHERE conversation_id = ?`,
			`DELETE FROM manual_overrides WHERE conversation_id = ?`,
			`DELETE FROM summaries WHERE conversation_id = ?`,
			`DELETE FROM conversations WHERE id = ?`,
		} {
			if _, err := tx.Exec(stmt, id); err != nil {
				return 0, fmt.Errorf("cleanup conversation %d: %w", id, err)
			}
		}
	}

	return len(ids), tx.Commit()
}
