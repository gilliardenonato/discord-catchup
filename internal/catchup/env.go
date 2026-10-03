package catchup

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// LoadDotEnv is a minimal KEY=VALUE parser so the project has no
// third-party dependency just to read a .env file. Existing environment
// variables always win. Safe to call with a path that doesn't exist (it's
// simply a no-op then) — every entry point calls this once at startup.
func LoadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if _, exists := os.LookupEnv(key); !exists {
			os.Setenv(key, value)
		}
	}
}

// InactivityFromEnv lets the inactivity window be tested without waiting
// the full 5 minutes the PRD specifies as the eventual default.
func InactivityFromEnv() time.Duration {
	const defaultSeconds = 5 * 60
	seconds := defaultSeconds
	if v := os.Getenv("CATCHUP_INACTIVITY_SECONDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			seconds = n
		}
	}
	return time.Duration(seconds) * time.Second
}

// MergeWindowFromEnv lets the merge window be tested without waiting the
// full 30 minutes the PRD specifies as the eventual default.
func MergeWindowFromEnv() time.Duration {
	const defaultSeconds = 30 * 60
	seconds := defaultSeconds
	if v := os.Getenv("CATCHUP_MERGE_WINDOW_SECONDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			seconds = n
		}
	}
	return time.Duration(seconds) * time.Second
}

const (
	// LinkModeDesktop opens the unofficial discord:// scheme, which Discord
	// Desktop registers as its handler and opens directly to the message.
	LinkModeDesktop = "desktop"
	// LinkModeWeb opens the official https://discord.com/channels/... link,
	// which always goes to the default browser (Discord Web) instead.
	LinkModeWeb = "web"
)

// LinkMode controls which scheme OpenConversation builds its deep link
// with. Defaults to LinkModeDesktop; set CATCHUP_LINK_MODE=web to prefer
// the browser instead (e.g. for someone who doesn't use Discord Desktop).
func LinkMode() string {
	if v := os.Getenv("CATCHUP_LINK_MODE"); v == LinkModeWeb {
		return LinkModeWeb
	}
	return LinkModeDesktop
}

// DiscordCredentialsFromEnv reads and validates the three env vars every
// Discord connection needs, shared by both entry points (the Wails app and
// cmd/listener) so they can't silently drift apart on what they accept.
func DiscordCredentialsFromEnv() (clientID, clientSecret, redirectURI string, err error) {
	clientID = os.Getenv("DISCORD_CLIENT_ID")
	clientSecret = os.Getenv("DISCORD_CLIENT_SECRET")
	redirectURI = os.Getenv("DISCORD_REDIRECT_URI")
	if clientID == "" || clientSecret == "" || redirectURI == "" {
		err = fmt.Errorf("configure DISCORD_CLIENT_ID / DISCORD_CLIENT_SECRET / DISCORD_REDIRECT_URI no .env antes de escolher canais")
	}
	return
}

// EnsureExecutableWorkingDir changes the process's working directory to the
// folder the running executable lives in. Only call this for a launch mode
// where the working directory otherwise can't be trusted (the Windows
// Run-key autostart entry launches with an unrelated cwd, unlike a
// double-click or Start Menu shortcut, which already default to the exe's
// own folder), otherwise .env and catchup.db, both read as relative paths,
// silently fail to be found.
func EnsureExecutableWorkingDir() error {
	exePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("obter caminho do executável: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(exePath)
	if err != nil {
		resolved = exePath
	}
	if err := os.Chdir(filepath.Dir(resolved)); err != nil {
		return fmt.Errorf("mudar diretório de trabalho: %w", err)
	}
	return nil
}
