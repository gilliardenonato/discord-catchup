package catchup

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"
)

// OllamaReachable reports whether a local Ollama server is up and
// responding at all — independent of whether any model has been pulled.
func OllamaReachable() bool {
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(ollamaHost() + "/api/version")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// IsModelPulled reports whether the given model already exists locally
// (GET /api/tags), so setup doesn't redownload it every time.
func IsModelPulled(model string) (bool, error) {
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(ollamaHost() + "/api/tags")
	if err != nil {
		return false, fmt.Errorf("consultar modelos instalados: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("consultar modelos instalados: status %d", resp.StatusCode)
	}

	var parsed struct {
		Models []struct {
			Model string `json:"model"`
			Name  string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return false, fmt.Errorf("decodificar modelos instalados: %w", err)
	}
	for _, m := range parsed.Models {
		if m.Model == model || m.Name == model {
			return true, nil
		}
	}
	return false, nil
}

// PullProgress mirrors one line of Ollama's streaming /api/pull response.
type PullProgress struct {
	Status    string `json:"status"`
	Completed int64  `json:"completed"`
	Total     int64  `json:"total"`
}

// PullModel downloads a model through Ollama's own API (not the `ollama`
// CLI — the app talks to the server directly), reporting progress as
// Ollama sends it, until the model is fully installed.
func PullModel(model string, onProgress func(PullProgress)) error {
	body, err := json.Marshal(map[string]any{"model": model, "stream": true})
	if err != nil {
		return err
	}

	client := &http.Client{Timeout: 0} // this can legitimately take many minutes
	resp, err := client.Post(ollamaHost()+"/api/pull", "application/json", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("iniciar download do modelo: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download do modelo retornou status %d", resp.StatusCode)
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var lastErr string
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var progress struct {
			PullProgress
			Error string `json:"error"`
		}
		if err := json.Unmarshal(line, &progress); err != nil {
			continue // a malformed line shouldn't abort an otherwise-working download
		}
		if progress.Error != "" {
			lastErr = progress.Error
			continue
		}
		if onProgress != nil {
			onProgress(progress.PullProgress)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("ler progresso do download: %w", err)
	}
	if lastErr != "" {
		return fmt.Errorf("ollama retornou erro durante o download: %s", lastErr)
	}
	return nil
}

// TestModel asks the model to answer one trivial prompt, confirming Ollama
// can actually load and run it — catches a corrupt download or a model
// too large for the machine's memory, which "the download finished" alone
// wouldn't.
func TestModel(model string) error {
	body, err := json.Marshal(map[string]any{
		"model":  model,
		"stream": false,
		"messages": []map[string]string{
			{"role": "user", "content": "Responda apenas com a palavra OK."},
		},
	})
	if err != nil {
		return err
	}

	client := &http.Client{Timeout: 2 * time.Minute}
	resp, err := client.Post(ollamaHost()+"/api/chat", "application/json", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("testar o modelo: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("teste do modelo retornou status %d", resp.StatusCode)
	}

	var parsed struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		Error string `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return fmt.Errorf("decodificar resposta do teste: %w", err)
	}
	if parsed.Error != "" {
		return fmt.Errorf("ollama retornou erro no teste: %s", parsed.Error)
	}
	return nil
}

// AIStatus is what the onboarding screen checks to decide whether to show
// itself at all.
type AIStatus struct {
	OllamaReachable bool   `json:"ollamaReachable"`
	ModelPulled     bool   `json:"modelPulled"`
	Model           string `json:"model"`
}

func GetAIStatus() AIStatus {
	status := AIStatus{Model: ollamaModel()}
	status.OllamaReachable = OllamaReachable()
	if status.OllamaReachable {
		pulled, err := IsModelPulled(status.Model)
		if err != nil {
			// Not fatal: GetAIStatus has no error return the UI can act on,
			// but a transient failure here shouldn't vanish silently, since
			// it can make the onboarding card show up as "needs setup" even
			// though the model is actually already installed.
			log.Printf("GetAIStatus: checking if %s is pulled: %v", status.Model, err)
		}
		status.ModelPulled = pulled
	}
	return status
}
