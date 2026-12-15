package appcore

import (
	"encoding/json"
	"fmt"
	"slices"
)

// tipsDismissedKey holds the dismissed tip IDs as a JSON list.
const tipsDismissedKey = "tips_dismissed"

// tipIDs are the tips the page has; a test keeps the list and the page in step.
var tipIDs = []string{
	"accounts-mirrored",
	"categorize-matching",
	"settings-reset-exports",
	"settings-start-over",
	"transfers-questions",
	"transfers-unpaired",
	"wallets-row-sum",
}

// dismissedTips returns the stored list. The caller holds c.mu.
func (c *Core) dismissedTips() ([]string, error) {
	v, err := c.led.Setting(tipsDismissedKey)
	if err != nil || v == "" {
		return []string{}, err
	}
	var ids []string
	if err := json.Unmarshal([]byte(v), &ids); err != nil {
		return nil, fmt.Errorf("the dismissed tips aren't readable: %w", err)
	}
	return ids, nil
}

// DismissedTips returns the IDs of the tips the user has dismissed, oldest first.
func (c *Core) DismissedTips() ([]string, error) {
	return call(c, "dismissed tips", c.dismissedTips)
}

// DismissTip records that the user dismissed the tip with the given ID. An ID
// that is empty or that no tip has is refused.
func (c *Core) DismissTip(id string) error {
	return callErr(c, "dismiss tip", func() error {
		if !slices.Contains(tipIDs, id) {
			return fmt.Errorf("the tip %q isn't known", id)
		}
		ids, err := c.dismissedTips()
		if err != nil {
			return err
		}
		if slices.Contains(ids, id) {
			return nil
		}
		b, err := json.Marshal(append(ids, id))
		if err != nil {
			return err
		}
		return c.led.SetSetting(tipsDismissedKey, string(b))
	})
}

// ResetTips forgets every dismissal, so each tip shows again.
func (c *Core) ResetTips() error {
	return callErr(c, "reset tips", func() error { return c.led.SetSetting(tipsDismissedKey, "") })
}
