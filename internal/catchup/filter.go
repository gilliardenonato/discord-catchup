package catchup

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
)

// lowSignalPhrases are whole-line matches (after trim+lowercase) that carry
// no real information on their own — acknowledgements, greetings, bare
// reactions. Checked per line, not per message, because plenty of people
// write one Discord message with several ideas separated by line breaks
// (Shift+Enter) instead of sending each as its own message.
var lowSignalPhrases = map[string]bool{
	"ok": true, "okay": true, "blz": true, "beleza": true,
	"valeu": true, "vlw": true, "obrigado": true, "obg": true,
	"de nada": true, "flw": true, "falou": true,
	"bom dia": true, "boa tarde": true, "boa noite": true,
	"👍": true, "👍🏻": true, "👍🏼": true, "👍🏽": true, "👍🏾": true, "👍🏿": true,
	"🙏": true, "😂": true, "😅": true, "😅😅": true,
}

// laughterRegex catches "kkkk", "kkkkkk", "hahaha", "rsrs" style laughter —
// content that's just repeated letters and carries no subject-matter
// information.
var laughterRegex = regexp.MustCompile(`^(k{3,}|(ha){2,}|(rs){2,})$`)

// solutionKeywords mark a message as likely describing a fix/resolution,
// which the PRD explicitly wants kept even if it would otherwise be pruned
// (e.g. it's short, or from a bot).
var solutionKeywords = []string{
	"corrigi", "corrigido", "resolvido", "resolvi", "resolveu",
	"voltou", "voltamos", "funcionando", "funciona agora",
	"certo agora", "arrumei", "consertei", "normalizado",
}

// customFilterCache holds the user's own added ignore-phrases, kept in
// memory instead of hitting the DB on every filtered message, refreshed
// via SetCustomFilters whenever they change. A plain mutex-guarded map,
// not a DB read, because isLowSignalLine has to stay a fast, synchronous
// check called from tight loops (FilterContext, cleanContent) with no
// *sql.DB in scope at all in some callers (ChannelMonitor's
// printFilteredContext, for one).
var (
	customFilterMu sync.RWMutex
	customFilters  = map[string]bool{}
)

// SetCustomFilters replaces the whole in-memory set of custom ignore
// phrases. Called once at startup (after loading them from the
// custom_filters table) and again every time the user adds/removes one.
func SetCustomFilters(phrases []string) {
	next := make(map[string]bool, len(phrases))
	for _, p := range phrases {
		p = strings.ToLower(strings.TrimSpace(p))
		if p != "" {
			next[p] = true
		}
	}
	customFilterMu.Lock()
	customFilters = next
	customFilterMu.Unlock()
}

func isCustomFilterPhrase(trimmedLower string) bool {
	customFilterMu.RLock()
	defer customFilterMu.RUnlock()
	return customFilters[trimmedLower]
}

func isLowSignalLine(trimmedLower string) bool {
	if trimmedLower == "" {
		return true
	}
	if lowSignalPhrases[trimmedLower] {
		return true
	}
	if isCustomFilterPhrase(trimmedLower) {
		return true
	}
	return laughterRegex.MatchString(trimmedLower)
}

// cleanContent drops filler lines from a (possibly multi-line) message
// body, keeping the rest in order. A message sent as "bom dia\nprodução caiu\nkkkk"
// becomes just "produção caiu".
func cleanContent(content string) string {
	lines := strings.Split(content, "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if isLowSignalLine(strings.ToLower(trimmed)) {
			continue
		}
		kept = append(kept, trimmed)
	}
	return strings.Join(kept, "\n")
}

func hasSolutionKeyword(content string) bool {
	lower := strings.ToLower(content)
	for _, kw := range solutionKeywords {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

// FilterContext reduces a conversation's messages to the ones worth
// sending downstream (to the LLM): the mentions themselves, replies to a
// kept message, anything indicating a solution,
// and anything that isn't obviously filler or bot noise once filler *lines*
// are stripped out of it. It always keeps at least the mention messages, so
// the result never loses the reason the conversation exists.
//
// Returned messages have Content replaced by their cleaned (filler-lines
// removed) version — conv.Messages itself is left untouched, since that's
// still the raw record persisted to SQLite.
func FilterContext(conv *Conversation) []Message {
	n := len(conv.Messages)
	if n == 0 {
		return nil
	}

	mentionSet := make(map[string]bool, len(conv.MentionMessageIDs))
	for _, id := range conv.MentionMessageIDs {
		mentionSet[id] = true
	}

	cleaned := make([]string, n)
	for i, msg := range conv.Messages {
		cleaned[i] = cleanContent(msg.Content)
	}

	keep := make([]bool, n)
	for i, msg := range conv.Messages {
		if mentionSet[msg.ID] {
			keep[i] = true
		}
	}

	// Replies to an already-kept message are part of the same thread.
	idIndex := make(map[string]int, n)
	for i, msg := range conv.Messages {
		idIndex[msg.ID] = i
	}
	for i, msg := range conv.Messages {
		if msg.ReplyToID != "" {
			if j, ok := idIndex[msg.ReplyToID]; ok && keep[j] {
				keep[i] = true
			}
		}
	}

	for i, msg := range conv.Messages {
		switch {
		case keep[i]:
			// already kept (mention or reply)
		case hasSolutionKeyword(cleaned[i]):
			keep[i] = true
		case cleaned[i] == "":
			// nothing left after stripping filler lines (or it was an
			// attachment/GIF with no real caption to begin with)
			keep[i] = false
		case msg.AuthorIsBot:
			keep[i] = false
		default:
			keep[i] = true
		}
	}

	filtered := make([]Message, 0, n)
	for i, msg := range conv.Messages {
		if keep[i] {
			msg.Content = cleaned[i]
			filtered = append(filtered, msg)
		}
	}
	return filtered
}

// printFilteredContext shows what the AI prompt would actually receive, so
// the filtering's reduction is visible and checkable in the terminal.
func printFilteredContext(conv *Conversation) {
	filtered := FilterContext(conv)

	fmt.Println()
	fmt.Println("Contexto filtrado (o que iria para a IA):")
	fmt.Println()
	fmt.Printf("Antes: %d mensagens\n", len(conv.Messages))
	fmt.Printf("Depois: %d mensagens relevantes\n\n", len(filtered))
	for _, msg := range filtered {
		fmt.Printf("%s: %s\n", msg.Author, msg.Content)
	}
}
