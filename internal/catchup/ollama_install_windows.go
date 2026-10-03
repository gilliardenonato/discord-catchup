//go:build windows

package catchup

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// OllamaDownloadURL is Ollama's own official Windows installer link (the
// href behind the download button on ollama.com/download/windows).
const OllamaDownloadURL = "https://ollama.com/download/OllamaSetup.exe"

// InstallOllama downloads Ollama's official installer and runs it
// silently (it's an Inno Setup installer, which supports these flags),
// then waits for the local server to actually come up before returning.
func InstallOllama(onDownloadProgress func(downloaded, total int64)) error {
	installerPath, err := downloadOllamaInstaller(onDownloadProgress)
	if err != nil {
		return err
	}
	defer os.Remove(installerPath)

	cmd := exec.Command(installerPath, "/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART")
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("executar instalador do Ollama: %w", err)
	}

	// The installer finishes before the Ollama service has necessarily
	// finished starting up — poll for a bit instead of assuming it's ready.
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if OllamaReachable() {
			return nil
		}
		time.Sleep(time.Second)
	}
	return fmt.Errorf("o instalador do Ollama terminou, mas o serviço não respondeu a tempo — tente abrir o Ollama manualmente")
}

func downloadOllamaInstaller(onProgress func(downloaded, total int64)) (string, error) {
	client := &http.Client{Timeout: 0}
	resp, err := client.Get(OllamaDownloadURL)
	if err != nil {
		return "", fmt.Errorf("baixar instalador do Ollama: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("baixar instalador do Ollama: status %d", resp.StatusCode)
	}

	out, err := os.CreateTemp("", "OllamaSetup-*.exe")
	if err != nil {
		return "", fmt.Errorf("criar arquivo temporário: %w", err)
	}
	defer out.Close()

	total := resp.ContentLength
	var downloaded int64
	buf := make([]byte, 256*1024)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := out.Write(buf[:n]); err != nil {
				os.Remove(out.Name())
				return "", fmt.Errorf("salvar instalador: %w", err)
			}
			downloaded += int64(n)
			if onProgress != nil {
				onProgress(downloaded, total)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			os.Remove(out.Name())
			return "", fmt.Errorf("baixar instalador do Ollama: %w", readErr)
		}
	}

	return filepath.Clean(out.Name()), nil
}
