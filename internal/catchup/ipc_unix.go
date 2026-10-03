//go:build !windows

package catchup

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
)

// dialDiscordIPC tries the usual XDG runtime locations and slots
// discord-ipc-0 through discord-ipc-9. Kept for the Linux/macOS port; the
// app is validated on Windows first.
func DialDiscordIPC() (io.ReadWriteCloser, error) {
	var dirs []string
	for _, envVar := range []string{"XDG_RUNTIME_DIR", "TMPDIR", "TEMP", "TMP"} {
		if v := os.Getenv(envVar); v != "" {
			dirs = append(dirs, v)
		}
	}
	dirs = append(dirs, "/tmp")

	var lastErr error
	for _, dir := range dirs {
		for i := 0; i < 10; i++ {
			path := filepath.Join(dir, fmt.Sprintf("discord-ipc-%d", i))
			conn, err := net.Dial("unix", path)
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
	}
	return nil, fmt.Errorf("no discord-ipc-N socket found (is Discord Desktop running?): %w", lastErr)
}
