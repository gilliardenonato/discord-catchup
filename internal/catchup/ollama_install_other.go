//go:build !windows

package catchup

import "fmt"

// Automated Ollama installation is Windows-only for now: a stub rather
// than a silent no-op, so a future macOS/Linux port notices this needs
// its own installer flow.
func InstallOllama(onDownloadProgress func(downloaded, total int64)) error {
	return fmt.Errorf("instalação automática do Ollama ainda não é suportada nesta plataforma")
}
