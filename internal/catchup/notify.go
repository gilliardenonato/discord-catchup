package catchup

import (
	"fmt"

	toast "git.sr.ht/~jackmordaunt/go-toast/v2"
)

// notificationAppID shows up in the Windows Action Center grouping our
// toasts. go-toast no-ops on non-Windows (bind_noop.go), so this file needs
// no build-tag split of its own.
const notificationAppID = "Discord Catchup"

// InitNotifications registers app metadata once (required for the toast to
// show a name/branding) and wires the click callback: onActivate receives
// the conversation id a notification was created for, decoded back out of
// ActivationArguments.
func InitNotifications(onActivate func(conversationID int64)) error {
	if err := toast.SetAppData(toast.AppData{AppID: notificationAppID}); err != nil {
		return fmt.Errorf("set toast app data: %w", err)
	}
	toast.SetActivationCallback(func(args string, _ []toast.UserData) {
		var id int64
		if _, err := fmt.Sscanf(args, "%d", &id); err == nil && onActivate != nil {
			onActivate(id)
		}
	})
	return nil
}

// NotifyActionNeeded shows a toast for a conversation whose status just
// came back "action". Clicking it invokes InitNotifications' callback with
// this same conversationID.
func NotifyActionNeeded(conversationID int64, title, body string) error {
	n := toast.Notification{
		AppID:               notificationAppID,
		Title:               title,
		Body:                body,
		ActivationArguments: fmt.Sprintf("%d", conversationID),
	}
	return n.Push()
}
