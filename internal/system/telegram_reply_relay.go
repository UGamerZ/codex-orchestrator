package system

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func telegramReplyPath(dir string, id int64) string {
	return filepath.Join(dir, fmt.Sprintf("%020d.json", id))
}

// Only the primary polls the bot. The other controller consumes replies the
// primary did not recognize. Files remain until the receiving offset is saved.
func (c *Controller) telegramUpdates(ctx context.Context) ([]Update, error) {
	dir := c.C.TelegramReplyDir
	if dir == "" || c.C.TelegramReplyPoller {
		return c.API.Updates(ctx, c.State.TelegramOffset)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var updates []Update
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || !strings.HasSuffix(name, ".json") {
			continue
		}
		id, err := strconv.ParseInt(strings.TrimSuffix(name, ".json"), 10, 64)
		if err != nil || id < 1 || name != filepath.Base(telegramReplyPath(dir, id)) {
			continue
		}
		path := filepath.Join(dir, name)
		if id < c.State.TelegramOffset {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				return nil, err
			}
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var update Update
		if json.Unmarshal(data, &update) != nil || update.ID != id || update.Message == nil || update.Message.Reply == nil {
			return nil, fmt.Errorf("invalid Telegram reply in local relay at update %d", id)
		}
		updates = append(updates, update)
	}
	return updates, nil
}
