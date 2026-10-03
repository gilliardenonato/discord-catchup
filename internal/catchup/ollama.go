package catchup

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

// Summary is what the local LLM turns a filtered conversation into.
type Summary struct {
	Title    string `json:"title"`
	Summary  string `json:"summary"`
	Status   string `json:"status"`   // action | follow | resolved
	Action   string `json:"action"`   // empty when status is "resolved"
	Priority string `json:"priority"` // low | medium | high
}

func ollamaHost() string {
	if v := os.Getenv("OLLAMA_HOST"); v != "" {
		return v
	}
	return "http://localhost:11434"
}

func ollamaModel() string {
	if v := os.Getenv("OLLAMA_MODEL"); v != "" {
		return v
	}
	return "qwen3:4b"
}

// summaryJSONSchema constrains Ollama's structured output so the model
// can't wander off into prose instead of the JSON we need to parse.
var summaryJSONSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"title":    map[string]any{"type": "string"},
		"summary":  map[string]any{"type": "string"},
		"status":   map[string]any{"type": "string", "enum": []string{"action", "follow", "resolved"}},
		"action":   map[string]any{"type": "string"},
		"priority": map[string]any{"type": "string", "enum": []string{"low", "medium", "high"}},
	},
	"required": []string{"title", "summary", "status", "priority"},
}

const summarySystemPrompt = `Você resume conversas do Discord para alguém que não teve tempo de ler.
Responda sempre em português.
"status" deve ser exatamente um de: "action" (precisa de uma ação da pessoa mencionada), "follow" (só precisa acompanhar, sem ação urgente), "resolved" (já foi resolvido).
"action" descreve em uma frase curta o que a pessoa precisa fazer; deixe uma string vazia se status for "resolved".
"priority" deve ser "low", "medium" ou "high".
"title" deve ser um título curto (poucas palavras). "summary" deve ter 1-2 frases resumindo o assunto e o desfecho.`

// summarizeConversation sends the already-filtered messages of a
// conversation to the local Ollama server and parses its structured
// response. Ollama is expected to already be running locally
// (`ollama serve`, or the desktop app) with the model pulled
// (`ollama pull <model>`).
func summarizeConversation(messages []Message) (Summary, error) {
	if len(messages) == 0 {
		return Summary{}, fmt.Errorf("no messages to summarize")
	}
	transcript := buildTranscript(messages)

	reqBody := map[string]any{
		"model": ollamaModel(),
		"messages": []map[string]string{
			{"role": "system", "content": summarySystemPrompt},
			{"role": "user", "content": transcript},
		},
		"stream": false,
		"format": summaryJSONSchema,
	}
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return Summary{}, fmt.Errorf("encode ollama request: %w", err)
	}

	client := &http.Client{Timeout: 2 * time.Minute}
	resp, err := client.Post(ollamaHost()+"/api/chat", "application/json", bytes.NewReader(payload))
	if err != nil {
		return Summary{}, fmt.Errorf(
			"não consegui falar com o Ollama em %s (rode 'ollama serve' ou abra o app Ollama, e confirme que o modelo %q foi baixado com 'ollama pull %s'): %w",
			ollamaHost(), ollamaModel(), ollamaModel(), err,
		)
	}
	defer resp.Body.Close()

	var parsed struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		Error string `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return Summary{}, fmt.Errorf("decode ollama response: %w", err)
	}
	if parsed.Error != "" {
		return Summary{}, fmt.Errorf("ollama retornou erro: %s", parsed.Error)
	}

	jsonText := extractJSONObject(parsed.Message.Content)
	if jsonText == "" {
		return Summary{}, fmt.Errorf("resposta do modelo não continha JSON reconhecível: %q", parsed.Message.Content)
	}

	var summary Summary
	if err := json.Unmarshal([]byte(jsonText), &summary); err != nil {
		return Summary{}, fmt.Errorf("parse do JSON do modelo falhou (%q): %w", jsonText, err)
	}
	return summary, nil
}

// buildTranscript is the exact text sent to the model, and also what
// contentHash hashes, so the cache invalidates whenever the filtered
// context that would be sent actually changes.
func buildTranscript(messages []Message) string {
	var transcript strings.Builder
	for _, msg := range messages {
		fmt.Fprintf(&transcript, "%s: %s\n", msg.Author, msg.Content)
	}
	return transcript.String()
}

// contentHash identifies a filtered conversation's content, so a cached
// summary can be reused as long as it hasn't changed, and invalidated the
// moment new messages get merged into it.
func contentHash(messages []Message) string {
	sum := sha256.Sum256([]byte(buildTranscript(messages)))
	return hex.EncodeToString(sum[:])
}

// extractJSONObject pulls out the first {...} block in s, in case the model
// wrapped its JSON in a markdown code fence or added commentary despite the
// structured-output constraint.
func extractJSONObject(s string) string {
	start := strings.Index(s, "{")
	end := strings.LastIndex(s, "}")
	if start == -1 || end == -1 || end < start {
		return ""
	}
	return s[start : end+1]
}
