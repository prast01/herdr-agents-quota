package limits

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/senna-lang/herdr-agent-usage/internal/planlabels"
)

const (
	codexWhamUsageURL  = "https://chatgpt.com/backend-api/wham/usage"
	codexWhamCacheTTL  = 60 * time.Second
	codexWhamTimeout   = 5 * time.Second
	codexWhamUserAgent = "codex-cli/0.178.0"
)

type codexWhamCacheEntry struct {
	fetchedAt time.Time
	limits    ProviderLimits
}

var (
	codexWhamMu    sync.Mutex
	codexWhamCache = map[string]codexWhamCacheEntry{}
)

type codexAuthFile struct {
	Tokens *struct {
		AccessToken string `json:"access_token"`
	} `json:"tokens"`
}

type codexWhamResponse struct {
	PlanType  *string `json:"plan_type"`
	RateLimit *struct {
		PrimaryWindow   *codexWhamWindow `json:"primary_window"`
		SecondaryWindow *codexWhamWindow `json:"secondary_window"`
	} `json:"rate_limit"`
}

type codexWhamWindow struct {
	UsedPercent        *float64 `json:"used_percent"`
	LimitWindowSeconds *int     `json:"limit_window_seconds"`
	ResetAt            *int64   `json:"reset_at"`
}

func readCodexAccessToken(home string) string {
	data, err := os.ReadFile(filepath.Join(home, "auth.json"))
	if err != nil {
		return ""
	}
	var auth codexAuthFile
	if err := json.Unmarshal(data, &auth); err != nil || auth.Tokens == nil {
		return ""
	}
	return strings.TrimSpace(auth.Tokens.AccessToken)
}

func whamWindowToLimit(w *codexWhamWindow) *LimitWindow {
	if w == nil || w.UsedPercent == nil || !isFiniteF(*w.UsedPercent) {
		return nil
	}
	out := &LimitWindow{UsedPercentage: *w.UsedPercent}
	if w.ResetAt != nil && *w.ResetAt > 0 {
		r := *w.ResetAt
		out.ResetsAt = &r
	}
	if w.LimitWindowSeconds != nil && *w.LimitWindowSeconds > 0 {
		m := *w.LimitWindowSeconds / 60
		out.WindowMinutes = &m
	}
	return out
}

// fetchCodexWhamUsage fetches live Codex rate limits from ChatGPT's wham/usage
// endpoint using the OAuth access token in <home>/auth.json. Returns nil when
// auth.json is absent or the request fails so callers fall back to rollouts.
func fetchCodexWhamUsage(home, providerID, label string, nowMs int64) *ProviderLimits {
	token := readCodexAccessToken(home)
	if token == "" {
		return nil
	}

	codexWhamMu.Lock()
	if entry, ok := codexWhamCache[home]; ok && time.Since(entry.fetchedAt) < codexWhamCacheTTL {
		cached := entry.limits
		codexWhamMu.Unlock()
		cached.ProviderID = providerID
		cached.Label = label
		return &cached
	}
	codexWhamMu.Unlock()

	req, err := http.NewRequest(http.MethodGet, codexWhamUsageURL, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", codexWhamUserAgent)

	client := &http.Client{Timeout: codexWhamTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}

	var parsed codexWhamResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil || parsed.RateLimit == nil {
		return nil
	}
	primary := whamWindowToLimit(parsed.RateLimit.PrimaryWindow)
	secondary := whamWindowToLimit(parsed.RateLimit.SecondaryWindow)
	if primary == nil && secondary == nil {
		return nil
	}

	out := ProviderLimits{
		ProviderID:  providerID,
		Label:       label,
		Primary:     primary,
		Secondary:   secondary,
		PlanType:    planlabels.CodexPlanLabel(parsed.PlanType),
		Source:      "codex api",
		FetchedAtMs: nowMs,
	}

	codexWhamMu.Lock()
	codexWhamCache[home] = codexWhamCacheEntry{fetchedAt: time.Now(), limits: out}
	codexWhamMu.Unlock()

	return &out
}
