//go:build windows

package catchup

import (
	"fmt"
	"io"
	"os"
)

// dialDiscordIPC tries pipe slots discord-ipc-0 through discord-ipc-9, since
// the client may already occupy the earlier ones (voice, overlay, etc).
func DialDiscordIPC() (io.ReadWriteCloser, error) {
	var lastErr error
	for i := 0; i < 10; i++ {
		path := fmt.Sprintf(`\\.\pipe\discord-ipc-%d`, i)
		f, err := os.OpenFile(path, os.O_RDWR, 0)
		if err == nil {
			return f, nil
		}
		lastErr = err
	}
	return nil, fmt.Errorf("no discord-ipc-N pipe responded (is Discord Desktop running?): %w", lastErr)
}
