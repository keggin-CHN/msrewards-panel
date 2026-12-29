package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

var stateWhitelist = map[string]bool{
	"Config.actionBuild":      true,
	"Config.actionDpl":        true,
	"Config.claimEmptyAt":     true,
	"Config.dailySetDoneDate": true,
	"Config.dailySetProcessed": true,
	"Config.dpl":              true,
	"Config.edge":             true,
	"Config.lastSearchProgress": true,
	"Config.monthlyState":     true,
	"Config.restrictedTimes":  true,
	"Config.runState":         true,
	"Config.searchGap":        true,
	"Config.searchLast":       true,
	"Config.searchPending":    true,
	"Config.signPoint":        true,
	"Config.tasks":            true,
}

type SafeStateSnapshot struct {
	Exists      bool           `json:"exists"`
	UpdatedAt   string         `json:"updatedAt"`
	Data        map[string]any `json:"data"`
	ActionNames []string       `json:"actionNames"`
	Redacted    []string       `json:"redactedKeys"`
}

func readSafeState(baseDir string) SafeStateSnapshot {
	path := filepath.Join(baseDir, ".ms_rewards_state.json")
	snap := SafeStateSnapshot{
		Data:        map[string]any{},
		ActionNames: []string{},
		Redacted:    []string{},
	}
	info, err := os.Stat(path)
	if err != nil {
		return snap
	}
	snap.Exists = true
	snap.UpdatedAt = info.ModTime().Format("2006-01-02 15:04:05")

	b, err := os.ReadFile(path)
	if err != nil {
		return snap
	}
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		return snap
	}
	for k, v := range raw {
		if stateWhitelist[k] {
			snap.Data[k] = v
			continue
		}
		if k == "Config.actionMap" {
			if s, ok := v.(string); ok && s != "" {
				var am map[string]string
				if json.Unmarshal([]byte(s), &am) == nil {
					for name := range am {
						snap.ActionNames = append(snap.ActionNames, name)
					}
				}
			}
			continue
		}
		low := k
		if containsSecretName(low) {
			snap.Redacted = append(snap.Redacted, k)
		}
	}
	return snap
}

func containsSecretName(k string) bool {
	s := k
	for _, pat := range []string{"token", "Token", "cookie", "Cookie", "auth", "Auth", "secret", "Secret", "pass", "Pass"} {
		for i := 0; i+len(pat) <= len(s); i++ {
			if s[i:i+len(pat)] == pat {
				return true
			}
		}
	}
	return false
}
