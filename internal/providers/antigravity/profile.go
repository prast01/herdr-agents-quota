/** Antigravity profile configuration binds one provider id to one app-data dir. */
package antigravity

import (
	"path/filepath"
	"strings"

	"github.com/senna-lang/herdr-agent-usage/internal/core"
)

const (
	// DefaultProfileID identifies the zero-configuration Antigravity account.
	DefaultProfileID = "agy"
	// DefaultProfileLabel is the default display label.
	DefaultProfileLabel = "Antigravity"
)

// ProfileSpec is one [[agy.profiles]] configuration entry.
type ProfileSpec struct {
	ID         string
	Label      string
	AppDataDir string
}

// AntigravityProfile is a validated profile bound to one Antigravity CLI
// app-data directory (e.g. ~/.gemini/antigravity-cli or an isolated container's
// .gemini/antigravity-cli).
type AntigravityProfile struct {
	ID         string
	Label      string
	AppDataDir string
	StateDir   string
	Implicit   bool
}

func normalizeProfileDir(path, home string) string {
	if home != "" && (path == "~" || strings.HasPrefix(path, "~/")) {
		path = filepath.Join(home, strings.TrimPrefix(path, "~"))
	}
	if path == "" {
		return ""
	}
	return filepath.Clean(path)
}

// DefaultAppDataDir returns Antigravity CLI's default app-data directory under home.
func DefaultAppDataDir(home string) string {
	if home == "" {
		return ""
	}
	return filepath.Join(home, filepath.FromSlash(defaultConfigDirName))
}

// ResolveProfiles validates unique absolute app-data directories. Malformed
// explicit config retains the default location without treating it as an
// attribution catch-all.
func ResolveProfiles(specs []ProfileSpec, env map[string]string, home string) []AntigravityProfile {
	defaultAppDataDir := DefaultAppDataDir(home)
	defaultStateDir := ""
	if override := env["USAGEBAR_STATE_DIR"]; override != "" {
		defaultStateDir = filepath.Clean(override)
	} else if defaultAppDataDir != "" {
		defaultStateDir = filepath.Join(defaultAppDataDir, stateDirName)
	}
	defaultProfile := func(implicit bool) AntigravityProfile {
		return AntigravityProfile{
			ID:         DefaultProfileID,
			Label:      DefaultProfileLabel,
			AppDataDir: defaultAppDataDir,
			StateDir:   defaultStateDir,
			Implicit:   implicit,
		}
	}
	if len(specs) == 0 {
		return []AntigravityProfile{defaultProfile(true)}
	}

	profiles := make([]AntigravityProfile, 0, len(specs))
	ids := make(map[string]bool)
	dirs := make(map[string]bool)
	for _, spec := range specs {
		appDataDir := normalizeProfileDir(spec.AppDataDir, home)
		if spec.ID == "" || appDataDir == "" || !filepath.IsAbs(appDataDir) || ids[spec.ID] || dirs[appDataDir] {
			continue
		}
		label := spec.Label
		if label == "" {
			label = spec.ID
		}
		ids[spec.ID] = true
		dirs[appDataDir] = true
		profiles = append(profiles, AntigravityProfile{
			ID:         spec.ID,
			Label:      label,
			AppDataDir: appDataDir,
			StateDir:   filepath.Join(appDataDir, stateDirName),
		})
	}
	if len(profiles) == 0 {
		return []AntigravityProfile{defaultProfile(false)}
	}
	return profiles
}

// ValidProfileSpecCount reports how many specs resolve to distinct app-data
// directories. Setup uses it to distinguish malformed config from no config.
func ValidProfileSpecCount(specs []ProfileSpec, home string) int {
	ids := make(map[string]bool)
	dirs := make(map[string]bool)
	count := 0
	for _, spec := range specs {
		appDataDir := normalizeProfileDir(spec.AppDataDir, home)
		if spec.ID == "" || appDataDir == "" || !filepath.IsAbs(appDataDir) || ids[spec.ID] || dirs[appDataDir] {
			continue
		}
		ids[spec.ID] = true
		dirs[appDataDir] = true
		count++
	}
	return count
}

// ResolveUsageForProfile resolves context usage for one pane from profile's
// own sessions directory.
func ResolveUsageForProfile(profile AntigravityProfile, sessionID, paneID, cwd *string) *core.ContextUsage {
	if profile.StateDir == "" {
		return nil
	}
	return ResolveUsageIn(SessionsDir(profile.StateDir), sessionID, paneID, cwd, nowUnixMs())
}

// MatchPaneProfile attributes an Antigravity pane to one configured profile.
// Exact conversation-id matches win over pane-id fallback; when multiple
// profiles previously occupied the same pane id (e.g. switching accounts in one
// pane), the single freshest fresh snapshot wins unless tied.
func MatchPaneProfile(profiles []AntigravityProfile, sessionID, paneID, cwd *string, nowMs int64) (string, bool) {
	// Pass 1: exact session id match across profiles.
	if sessionID != nil && *sessionID != "" {
		matchID := ""
		var matchSnap Snapshot
		tied := false
		for _, p := range profiles {
			if p.StateDir == "" {
				continue
			}
			snap, ok := resolveBySession(SessionsDir(p.StateDir), sessionID, paneID, nowMs)
			if !ok {
				continue
			}
			if matchID == "" {
				matchID = p.ID
				matchSnap = snap
			} else if snap.UpdatedAtMs > matchSnap.UpdatedAtMs {
				matchID = p.ID
				matchSnap = snap
				tied = false
			} else if snap.UpdatedAtMs == matchSnap.UpdatedAtMs {
				tied = true
			}
		}
		if matchID != "" && !tied {
			// Verify no other profile has a strictly newer fresh snapshot on
			// the same pane (e.g. user exited one agy profile and launched a
			// different agy profile in the same pane while Herdr still reports
			// the previous session id).
			if newerID, newerSnap, ok := newestPaneMatch(profiles, paneID, cwd, nowMs); ok && newerSnap.UpdatedAtMs > matchSnap.UpdatedAtMs {
				return newerID, true
			}
			return matchID, true
		}
	}

	// Pass 2: freshest unambiguous pane-id match across profiles.
	if matchID, _, ok := newestPaneMatch(profiles, paneID, cwd, nowMs); ok {
		return matchID, true
	}
	return "", false
}

func newestPaneMatch(profiles []AntigravityProfile, paneID, cwd *string, nowMs int64) (string, Snapshot, bool) {
	if paneID == nil || *paneID == "" {
		return "", Snapshot{}, false
	}
	matchID := ""
	var newest Snapshot
	tied := false
	for _, p := range profiles {
		if p.StateDir == "" {
			continue
		}
		snap, ok := resolveByPane(SessionsDir(p.StateDir), paneID, cwd, nowMs)
		if !ok {
			continue
		}
		if matchID == "" {
			matchID = p.ID
			newest = snap
		} else if snap.UpdatedAtMs > newest.UpdatedAtMs {
			matchID = p.ID
			newest = snap
			tied = false
		} else if snap.UpdatedAtMs == newest.UpdatedAtMs {
			tied = true
		}
	}
	if matchID == "" || tied {
		return "", Snapshot{}, false
	}
	return matchID, newest, true
}
