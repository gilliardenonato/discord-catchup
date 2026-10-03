//go:build !windows

package catchup

import "fmt"

// SetAutostart/GetAutostartEnabled are Windows-only for now: kept as
// explicit stubs rather than silently doing nothing, so a future
// macOS/Linux port notices this needs real work.
func SetAutostart(enabled bool) error {
	return fmt.Errorf("autostart ainda não é suportado nesta plataforma")
}

func GetAutostartEnabled() (bool, error) {
	return false, nil
}
