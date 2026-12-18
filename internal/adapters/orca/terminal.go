package orca

import (
	"context"
	"encoding/json"
	"strings"
)

// A terminal handle alone is not proof of a plain shell. Require a live
// local pane and a complete agent inventory for its exact workspace.
// Neither terminal previews nor conversation text are retained.
func (c Client) dedicated(ctx context.Context, handle string) bool {
	var show struct {
		Terminal struct {
			Handle, ExecutionHostID, WorktreeID, TabID, LeafID string
			Connected, Writable                                bool
			Orphaned                                           *bool
			AgentWait                                          json.RawMessage
		}
	}
	if c.call(ctx, []string{"terminal", "show", "--terminal", handle}, "", &show) != nil {
		return false
	}
	t := show.Terminal
	if t.Handle != handle || t.ExecutionHostID != "local" || !t.Connected || !t.Writable || t.Orphaned == nil || *t.Orphaned || string(t.AgentWait) != "null" {
		return false
	}
	if t.WorktreeID == "" || len(t.WorktreeID) > 4096 || strings.ContainsAny(t.WorktreeID, "\r\n\x00") || !identifier(t.TabID) || !identifier(t.LeafID) {
		return false
	}
	var list struct {
		Agents    []struct{ PaneKey string }
		Truncated *bool
	}
	if c.call(ctx, []string{"agent", "list", "--worktree", "id:" + t.WorktreeID}, "", &list) != nil || list.Truncated == nil || *list.Truncated || list.Agents == nil {
		return false
	}
	for _, agent := range list.Agents {
		if agent.PaneKey == "" || agent.PaneKey == t.TabID+":"+t.LeafID {
			return false
		}
	}
	return true
}
