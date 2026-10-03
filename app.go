package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"sync"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"discord-catchup/internal/catchup"
)

// ConversationSavedEvent is the Wails event name emitted whenever a
// watched conversation closes and gets persisted, so the frontend can
// refresh its list right when there's actually something new — instead of
// polling GetCatchup blindly on a timer.
const ConversationSavedEvent = "conversation-saved"

// AISetupProgressEvent carries AISetupProgress updates while SetupAI runs.
// It can take minutes (installing Ollama, downloading a ~2.5GB model), so
// the frontend needs a running commentary, not just a final promise
// resolution.
const AISetupProgressEvent = "ai-setup-progress"

// OpenConversationEvent tells the frontend to open the detail modal for a
// specific conversation id — emitted when the user clicks a Windows toast
// notification (see notifyIfActionNeeded/catchup.InitNotifications).
const OpenConversationEvent = "open-conversation"

type AISetupProgress struct {
	Stage     string `json:"stage"` // installing-ollama | downloading-model | testing | done | error
	Message   string `json:"message"`
	Completed int64  `json:"completed,omitempty"`
	Total     int64  `json:"total,omitempty"`
}

// App is the Wails-bound struct: every exported method on it becomes
// callable from the React frontend (Wails generates the TS bindings for
// them automatically). It's a thin adapter over CatchupService and the
// background watcher, same business logic the CLI listener uses, no
// duplication.
type App struct {
	ctx context.Context
	db  *sql.DB
	svc *catchup.CatchupService

	// reconfigMu serializes the whole "tear down, reconnect" sequence in
	// applyWatchedChannels across its four independent callers (startup's
	// background goroutine, SetWatchedChannels, Pause, Resume). mu below
	// only protects individual field reads/writes, not that whole
	// operation, so without this a second call arriving mid-reconnect
	// could overwrite session/watchManager without ever closing the one
	// the first call was still setting up.
	reconfigMu sync.Mutex

	mu           sync.Mutex
	session      *catchup.DiscordSession
	watchManager *catchup.WatchManager
	monitorErr   string
}

func NewApp() *App {
	return &App{}
}

// startup is called when the app starts. The context is saved so we can
// call the runtime methods later, the database is opened once here, and if
// channels were already picked in a previous run it reconnects to Discord
// and resumes watching them automatically in the background, without any
// terminal or prompt.
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	catchup.LoadDotEnv(".env")

	db, err := catchup.OpenDB(catchup.DefaultDBPath)
	if err != nil {
		// There's no user-facing error channel during startup, so at least
		// make the failure loud instead of the app silently having no data.
		panic(fmt.Sprintf("abrir %s: %v", catchup.DefaultDBPath, err))
	}
	a.db = db
	a.svc = catchup.NewCatchupService(db, catchup.DefaultDBPath)

	if err := catchup.InitNotifications(func(conversationID int64) {
		runtime.WindowShow(a.ctx)
		runtime.EventsEmit(a.ctx, OpenConversationEvent, conversationID)
	}); err != nil {
		log.Printf("init notifications: %v", err)
	} else {
		log.Printf("init notifications: ok")
	}

	if days, err := catchup.GetRetentionDays(a.db); err != nil {
		log.Printf("read retention_days: %v", err)
	} else if days > 0 {
		if err := catchup.CleanupOldData(a.db, days); err != nil {
			log.Printf("cleanup old data: %v", err)
		}
	}

	go func() {
		channels, err := catchup.GetWatchedChannels(a.db)
		if err != nil || len(channels) == 0 {
			return // nothing picked yet — user needs to choose channels first
		}
		a.applyWatchedChannels(channels)
	}()
}

// onBeforeClose runs when the user clicks the window's close button. It
// hides the window instead of exiting: the app keeps watching in the
// background from the tray. Use the tray's "Sair" item (or Task Manager)
// to actually quit.
func (a *App) onBeforeClose(ctx context.Context) bool {
	runtime.WindowHide(ctx)
	return true // prevent the default close
}

// GetCatchup lists conversations from the last `hours` hours, summarized
// (using the cache whenever possible).
func (a *App) GetCatchup(hours int) ([]catchup.CatchupItem, error) {
	return a.svc.GetCatchup(hours)
}

// GetCatchupRange is GetCatchup's counterpart for the "Personalizado" date
// range picker — fromDate/toDate are "YYYY-MM-DD".
func (a *App) GetCatchupRange(fromDate, toDate string) ([]catchup.CatchupItem, error) {
	return a.svc.GetCatchupRange(fromDate, toDate)
}

// GetConversation returns the full detail behind one conversation: raw
// transcript, filtered context, and cached summary if there is one.
func (a *App) GetConversation(id int64) (*catchup.ConversationDetail, error) {
	return a.svc.GetConversation(id)
}

// OpenConversation returns the Discord deep link for a conversation.
func (a *App) OpenConversation(id int64) (string, error) {
	return a.svc.OpenConversation(id)
}

// MarkResolved/ClearOverride let the user override the AI's inferred
// status by hand. MarkResolved sticks until the conversation's content
// actually changes (e.g. it reopens via a merge).
func (a *App) MarkResolved(id int64) error {
	return a.svc.MarkResolved(id)
}

func (a *App) ClearOverride(id int64) error {
	return a.svc.ClearOverride(id)
}

// GetCustomFilters/AddCustomFilter/RemoveCustomFilter manage the user's own
// ignore-phrases for the context filter.
func (a *App) GetCustomFilters() ([]string, error) {
	return a.svc.GetCustomFilters()
}

func (a *App) AddCustomFilter(phrase string) error {
	return a.svc.AddCustomFilter(phrase)
}

func (a *App) RemoveCustomFilter(phrase string) error {
	return a.svc.RemoveCustomFilter(phrase)
}

// GetSettings returns the current configuration (env-backed for now).
func (a *App) GetSettings() catchup.Settings {
	return a.svc.GetSettings()
}

// GetRetentionDays/SetRetentionDays and GetResourceUsage back the
// Configurações screen's retention section (item 5).
func (a *App) GetRetentionDays() (int, error) {
	return a.svc.GetRetentionDays()
}

func (a *App) SetRetentionDays(days int) error {
	return a.svc.SetRetentionDays(days)
}

func (a *App) GetResourceUsage() catchup.ResourceUsage {
	return a.svc.GetResourceUsage()
}

// GetInactivitySeconds/SetInactivitySeconds and GetMergeWindowSeconds/
// SetMergeWindowSeconds back Configurações' "Tempo de espera" section —
// changes apply on the next reconnect (Pausar/Retomar or app restart).
func (a *App) GetInactivitySeconds() (int, error) {
	return a.svc.GetInactivitySeconds()
}

func (a *App) SetInactivitySeconds(seconds int) error {
	return a.svc.SetInactivitySeconds(seconds)
}

func (a *App) GetMergeWindowSeconds() (int, error) {
	return a.svc.GetMergeWindowSeconds()
}

func (a *App) SetMergeWindowSeconds(seconds int) error {
	return a.svc.SetMergeWindowSeconds(seconds)
}

// GetWatchedChannels returns the channels currently configured to be
// watched automatically in the background.
func (a *App) GetWatchedChannels() ([]catchup.WatchedChannel, error) {
	return catchup.GetWatchedChannels(a.db)
}

// ListAvailableChannels connects to Discord (prompting the user to approve
// the app the first time ever, reusing a cached token afterwards) and
// returns every text channel across every shared server, for the
// channel-picker screen to show as checkboxes.
func (a *App) ListAvailableChannels() ([]catchup.AvailableChannel, error) {
	clientID, clientSecret, redirectURI, err := catchup.DiscordCredentialsFromEnv()
	if err != nil {
		return nil, err
	}
	session, err := catchup.Connect(a.db, clientID, clientSecret, redirectURI)
	if err != nil {
		return nil, err
	}
	defer session.Close() // just listing — applyWatchedChannels opens its own long-lived session
	return session.ListChannels()
}

// SetWatchedChannels saves the user's channel selection and (re)starts
// background watching with it immediately, tearing down any previous
// watch session first.
func (a *App) SetWatchedChannels(channels []catchup.WatchedChannel) error {
	if err := catchup.SetWatchedChannels(a.db, channels); err != nil {
		return err
	}
	return a.applyWatchedChannels(channels)
}

// MonitoringStatus is what the UI polls to show whether the background
// watcher is actually connected and listening right now.
type MonitoringStatus struct {
	Watching bool   `json:"watching"`
	Paused   bool   `json:"paused"`
	Username string `json:"username"`
	Error    string `json:"error,omitempty"`
}

func (a *App) GetMonitoringStatus() MonitoringStatus {
	a.mu.Lock()
	watching := a.watchManager != nil && a.watchManager.Running()
	username := ""
	if a.session != nil {
		username = a.session.MyUsername
	}
	errText := a.monitorErr
	a.mu.Unlock()

	status := MonitoringStatus{Watching: watching, Username: username, Error: errText}
	if !watching && errText == "" {
		if channels, err := catchup.GetWatchedChannels(a.db); err == nil && len(channels) > 0 {
			status.Paused = true
		}
	}
	return status
}

// Pause disconnects from Discord without forgetting which channels are
// watched — Resume reconnects to the same ones. Used by the tray's
// Pausar/Retomar menu item.
func (a *App) Pause() error {
	return a.applyWatchedChannels(nil)
}

func (a *App) Resume() error {
	channels, err := catchup.GetWatchedChannels(a.db)
	if err != nil {
		return err
	}
	return a.applyWatchedChannels(channels)
}

// GetAIStatus reports whether Ollama is reachable and whether the model
// this app uses has already been pulled — the onboarding screen only shows
// itself when something here is missing.
func (a *App) GetAIStatus() catchup.AIStatus {
	return catchup.GetAIStatus()
}

// SetupAI drives the whole onboarding flow: install Ollama if it isn't
// reachable, pull the model if it isn't present, then run one test prompt
// to confirm it actually works, emitting AISetupProgressEvent the whole
// way so the UI can show real progress instead of a spinner.
func (a *App) SetupAI() error {
	emit := func(p AISetupProgress) {
		runtime.EventsEmit(a.ctx, AISetupProgressEvent, p)
	}

	status := catchup.GetAIStatus()
	model := status.Model

	if !status.OllamaReachable {
		emit(AISetupProgress{Stage: "installing-ollama", Message: "Baixando o Ollama..."})
		err := catchup.InstallOllama(func(downloaded, total int64) {
			emit(AISetupProgress{Stage: "installing-ollama", Message: "Baixando o Ollama...", Completed: downloaded, Total: total})
		})
		if err != nil {
			emit(AISetupProgress{Stage: "error", Message: err.Error()})
			return err
		}
	}

	pulled, err := catchup.IsModelPulled(model)
	if err != nil {
		emit(AISetupProgress{Stage: "error", Message: err.Error()})
		return err
	}
	if !pulled {
		emit(AISetupProgress{Stage: "downloading-model", Message: fmt.Sprintf("Baixando %s...", model)})
		if err := catchup.PullModel(model, func(p catchup.PullProgress) {
			emit(AISetupProgress{Stage: "downloading-model", Message: p.Status, Completed: p.Completed, Total: p.Total})
		}); err != nil {
			emit(AISetupProgress{Stage: "error", Message: err.Error()})
			return err
		}
	}

	emit(AISetupProgress{Stage: "testing", Message: "Testando o modelo..."})
	if err := catchup.TestModel(model); err != nil {
		emit(AISetupProgress{Stage: "error", Message: err.Error()})
		return err
	}

	emit(AISetupProgress{Stage: "done", Message: "Pronto!"})
	return nil
}

// GetAutostartEnabled/SetAutostart control whether Windows launches the
// app hidden on login.
func (a *App) GetAutostartEnabled() (bool, error) {
	return catchup.GetAutostartEnabled()
}

func (a *App) SetAutostart(enabled bool) error {
	return catchup.SetAutostart(enabled)
}

// applyWatchedChannels tears down any previous connection, then — if
// there's at least one channel to watch — connects fresh and starts
// watching all of them, running the dispatch loop in the background for
// as long as the app stays open.
func (a *App) applyWatchedChannels(channels []catchup.WatchedChannel) error {
	a.reconfigMu.Lock()
	defer a.reconfigMu.Unlock()

	a.mu.Lock()
	if a.watchManager != nil {
		a.watchManager.Stop() // marks it as intentional so Run() doesn't report this as an error
	} else if a.session != nil {
		a.session.Close()
	}
	a.session = nil
	a.watchManager = nil
	a.mu.Unlock()

	if len(channels) == 0 {
		return nil
	}

	clientID, clientSecret, redirectURI, err := catchup.DiscordCredentialsFromEnv()
	if err != nil {
		a.setMonitorErr(err)
		return err
	}
	session, err := catchup.Connect(a.db, clientID, clientSecret, redirectURI)
	if err != nil {
		a.setMonitorErr(err)
		return err
	}
	wm, err := catchup.StartWatching(a.db, session, channels, func(conv *catchup.Conversation) {
		runtime.EventsEmit(a.ctx, ConversationSavedEvent)
		a.notifyIfActionNeeded(conv.DBID)
	})
	if err != nil {
		session.Close()
		a.setMonitorErr(err)
		return err
	}

	a.mu.Lock()
	a.session = session
	a.watchManager = wm
	a.monitorErr = ""
	a.mu.Unlock()

	go func() {
		if err := wm.Run(); err != nil {
			a.setMonitorErr(err)
		}
	}()
	return nil
}

func (a *App) setMonitorErr(err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.monitorErr = err.Error()
}

// TestNotification fires a toast with no conversation behind it, so the
// user can check the notification pipeline itself works (Windows
// permissions, Focus Assist, etc.) without waiting for a real mention to
// close.
func (a *App) TestNotification() error {
	return catchup.NotifyActionNeeded(0, "Teste de notificação", "Se você está vendo isso, as notificações estão funcionando.")
}

// notifyIfActionNeeded summarizes a just-closed conversation right away
// (reusing the same pipeline GetCatchup uses) and fires a Windows toast if
// it needs the user's attention — instead of only finding out next time
// they open the app.
func (a *App) notifyIfActionNeeded(conversationID int64) {
	item, err := a.svc.GetCatchupItem(conversationID)
	if err != nil {
		log.Printf("notifyIfActionNeeded: %v", err)
		return
	}
	if item.Status != "action" {
		log.Printf("notifyIfActionNeeded: conversation %d status %q, not notifying", conversationID, item.Status)
		return
	}
	if err := catchup.NotifyActionNeeded(conversationID, item.Title, item.Summary); err != nil {
		log.Printf("notify action needed: %v", err)
		return
	}
	log.Printf("notify action needed: pushed toast for conversation %d (%q)", conversationID, item.Title)
}
