package antigravity

import (
	"path/filepath"
	"testing"
)

func TestResolveProfiles_DefaultsAndMultiProfile(t *testing.T) {
	home := t.TempDir()
	// Empty specs → single implicit default profile.
	got := ResolveProfiles(nil, nil, home)
	if len(got) != 1 || !got[0].Implicit || got[0].ID != DefaultProfileID {
		t.Fatalf("unexpected default profile: %+v", got)
	}
	wantAppDir := filepath.Join(home, ".gemini", "antigravity-cli")
	if got[0].AppDataDir != wantAppDir || got[0].StateDir != filepath.Join(wantAppDir, stateDirName) {
		t.Fatalf("unexpected paths: %+v", got[0])
	}

	// Explicit multi-profile with ~ expansion and dedup.
	specs := []ProfileSpec{
		{ID: "agy", Label: "default", AppDataDir: "~/.gemini/antigravity-cli"},
		{ID: "agy-lembaga", Label: "lembaga", AppDataDir: "~/kontainer-config/agy-lembaga/.gemini/antigravity-cli"},
		{ID: "agy-lembaga", Label: "dup-id", AppDataDir: "~/kontainer-config/other/.gemini/antigravity-cli"},
		{ID: "agy-dup-dir", Label: "dup-dir", AppDataDir: "~/kontainer-config/agy-lembaga/.gemini/antigravity-cli"},
		{ID: "bad-rel", Label: "rel", AppDataDir: "relative/path"},
	}
	got = ResolveProfiles(specs, nil, home)
	if len(got) != 2 {
		t.Fatalf("len=%d want 2: %+v", len(got), got)
	}
	if ValidProfileSpecCount(specs, home) != 2 {
		t.Fatalf("ValidProfileSpecCount=%d want 2", ValidProfileSpecCount(specs, home))
	}
	if got[1].ID != "agy-lembaga" || got[1].Label != "lembaga" || got[1].Implicit {
		t.Fatalf("unexpected second profile: %+v", got[1])
	}
}

func TestMatchPaneProfile_SessionAndPaneFallback(t *testing.T) {
	home := t.TempDir()
	p1Dir := filepath.Join(home, "p1", ".gemini", "antigravity-cli")
	p2Dir := filepath.Join(home, "p2", ".gemini", "antigravity-cli")
	profiles := ResolveProfiles([]ProfileSpec{
		{ID: "agy-one", Label: "one", AppDataDir: p1Dir},
		{ID: "agy-two", Label: "two", AppDataDir: p2Dir},
	}, nil, home)

	const nowMs int64 = 1_800_000_000_000
	if err := WriteSnapshot(SessionsDir(profiles[0].StateDir), Snapshot{
		SessionID:   "conv-1",
		PaneID:      "w1:p1",
		Cwd:         "/repo",
		UpdatedAtMs: nowMs - 10_000,
	}); err != nil {
		t.Fatal(err)
	}
	if err := WriteSnapshot(SessionsDir(profiles[1].StateDir), Snapshot{
		SessionID:   "conv-2",
		PaneID:      "w1:p2",
		Cwd:         "/repo",
		UpdatedAtMs: nowMs - 5_000,
	}); err != nil {
		t.Fatal(err)
	}

	s1, p1, cwd := "conv-1", "w1:p1", "/repo"
	if id, ok := MatchPaneProfile(profiles, &s1, &p1, &cwd, nowMs); !ok || id != "agy-one" {
		t.Fatalf("session match = (%q, %v), want (agy-one, true)", id, ok)
	}
	// Pane fallback when session id is missing or rotated.
	p2 := "w1:p2"
	if id, ok := MatchPaneProfile(profiles, nil, &p2, &cwd, nowMs); !ok || id != "agy-two" {
		t.Fatalf("pane fallback = (%q, %v), want (agy-two, true)", id, ok)
	}
	// Newer snapshot on same pane from another profile overrides older session id.
	if err := WriteSnapshot(SessionsDir(profiles[1].StateDir), Snapshot{
		SessionID:   "conv-3",
		PaneID:      "w1:p1",
		Cwd:         "/repo",
		UpdatedAtMs: nowMs - 1_000,
	}); err != nil {
		t.Fatal(err)
	}
	if id, ok := MatchPaneProfile(profiles, &s1, &p1, &cwd, nowMs); !ok || id != "agy-two" {
		t.Fatalf("switched profile on pane = (%q, %v), want (agy-two, true)", id, ok)
	}
}
