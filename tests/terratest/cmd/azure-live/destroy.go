package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Inspect the saved plan before passing it to Terraform. A stale or misplaced
// state file must never let a rehearsal delete resources in another group.
func (m manifest) checkDestroyPlan(raw []byte) error {
	var plan struct {
		Changes []struct {
			Address, Mode string
			Change        struct {
				Actions []string
				Before  struct{ ID string }
			}
		} `json:"resource_changes"`
	}
	if err := json.Unmarshal(raw, &plan); err != nil {
		return err
	}
	for _, r := range plan.Changes {
		if r.Mode != "managed" {
			continue
		}
		for _, action := range r.Change.Actions {
			if action == "no-op" {
				continue
			}
			if action != "delete" || !m.ownsResourceID(r.Change.Before.ID) {
				return fmt.Errorf("unexpected destroy plan for %s", r.Address)
			}
		}
	}
	return nil
}

func (m manifest) ownsResourceID(id string) bool {
	parts := strings.Split(strings.Trim(id, "/"), "/")
	if len(parts) < 4 || !strings.EqualFold(parts[0], "subscriptions") || !strings.EqualFold(parts[1], m.Subscription) || !strings.EqualFold(parts[2], "resourceGroups") {
		return false
	}
	for _, group := range []string{m.Group, m.Nodes, m.VaultGroup} {
		if strings.EqualFold(parts[3], group) {
			return true
		}
	}
	return false
}
