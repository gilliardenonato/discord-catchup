package catchup

import "time"

// ParseMessage extracts a Message from a raw MESSAGE_CREATE DISPATCH event.
// Shared by cmd/listener (single channel, interactive) and the Wails app's
// background WatchManager (multiple channels).
func ParseMessage(evt map[string]any) (Message, bool) {
	data, _ := evt["data"].(map[string]any)
	raw, _ := data["message"].(map[string]any)
	if raw == nil {
		raw = data // some payloads may put message fields directly under data
	}

	id, _ := raw["id"].(string)
	content, _ := raw["content"].(string)
	author, _ := raw["author"].(map[string]any)
	authorName, _ := author["username"].(string)
	if authorName == "" {
		return Message{}, false
	}

	var mentionIDs []string
	if mentions, ok := raw["mentions"].([]any); ok {
		for _, m := range mentions {
			mm, _ := m.(map[string]any)
			if id, _ := mm["id"].(string); id != "" {
				mentionIDs = append(mentionIDs, id)
			}
		}
	}

	timestamp := time.Now()
	if ts, _ := raw["timestamp"].(string); ts != "" {
		if parsed, err := time.Parse(time.RFC3339, ts); err == nil {
			timestamp = parsed
		}
	}

	authorIsBot, _ := author["bot"].(bool)

	hasAttachment := false
	if atts, ok := raw["attachments"].([]any); ok && len(atts) > 0 {
		hasAttachment = true
	}
	if embeds, ok := raw["embeds"].([]any); ok && len(embeds) > 0 {
		hasAttachment = true
	}

	replyToID := ""
	if ref, ok := raw["message_reference"].(map[string]any); ok {
		replyToID, _ = ref["message_id"].(string)
	}

	return Message{
		ID:            id,
		Author:        authorName,
		Content:       content,
		Timestamp:     timestamp,
		Mentions:      mentionIDs,
		AuthorIsBot:   authorIsBot,
		HasAttachment: hasAttachment,
		ReplyToID:     replyToID,
	}, true
}

// DispatchChannelID pulls the channel_id a MESSAGE_CREATE dispatch belongs
// to, checking both places it's been observed to show up, so WatchManager
// can route it to the right per-channel ChannelMonitor.
func DispatchChannelID(evt map[string]any) string {
	data, _ := evt["data"].(map[string]any)
	if cid, _ := data["channel_id"].(string); cid != "" {
		return cid
	}
	if raw, _ := data["message"].(map[string]any); raw != nil {
		if cid, _ := raw["channel_id"].(string); cid != "" {
			return cid
		}
	}
	return ""
}
