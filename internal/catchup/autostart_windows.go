//go:build windows

package catchup

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows/registry"
)

const autostartValueName = "DiscordCatchup"
const autostartKeyPath = `Software\Microsoft\Windows\CurrentVersion\Run`

// SetAutostart adds (or removes) a value under the current user's Run key
// pointing at this executable with --hidden, so Windows launches it
// silently in the background on login.
func SetAutostart(enabled bool) error {
	key, err := registry.OpenKey(registry.CURRENT_USER, autostartKeyPath, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("abrir chave de registro: %w", err)
	}
	defer key.Close()

	if !enabled {
		if err := key.DeleteValue(autostartValueName); err != nil && err != registry.ErrNotExist {
			return fmt.Errorf("remover entrada de autostart: %w", err)
		}
		return nil
	}

	exePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("obter caminho do executável: %w", err)
	}
	command := fmt.Sprintf(`%q --hidden`, exePath)
	if err := key.SetStringValue(autostartValueName, command); err != nil {
		return fmt.Errorf("gravar entrada de autostart: %w", err)
	}
	return nil
}

// GetAutostartEnabled reports whether the Run key entry is currently set.
func GetAutostartEnabled() (bool, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, autostartKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return false, fmt.Errorf("abrir chave de registro: %w", err)
	}
	defer key.Close()

	_, _, err = key.GetStringValue(autostartValueName)
	if err == registry.ErrNotExist {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("ler entrada de autostart: %w", err)
	}
	return true, nil
}
