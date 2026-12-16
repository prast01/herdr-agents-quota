/**
 * Antigravity CLI limit collection.
 *
 * Antigravity keeps no local limits file the way Claude's statusLine cache
 * does; its statusLine payload is the only local surface, exactly like this
 * provider's context resolution. The collector therefore reads the newest
 * fresh snapshot across every session under sessionsDir rather than one keyed
 * by pane or session: quota is billed per Google account, not per
 * conversation, so whichever pane last reported the account's usage speaks
 * for the whole account.
 */
package limits

import (
	"time"

	"github.com/senna-lang/herdr-agent-usage/internal/providers/antigravity"
)

// CollectAntigravityLimitsOptions injects the sessions directory for tests.
type CollectAntigravityLimitsOptions struct {
	SessionsDir string
}

// antigravityFiveHourWindowMinutes and antigravityWeeklyWindowMinutes are the
// rolling window durations Antigravity reports for its quota buckets; recorded
// as display hints while ResetsAt (parsed from reset_time) drives countdowns.
const (
	antigravityFiveHourWindowMinutes = 300
	antigravityWeeklyWindowMinutes   = 10080
)

// CollectAntigravityLimits builds a ProviderLimits from the freshest
// Antigravity statusLine snapshot across every known session.
//
// Newer Antigravity builds report rolling 5-hour buckets ("gemini-5h", "3p-5h")
// alongside weekly allotments ("gemini-weekly", "3p-weekly"). When "gemini-5h"
// is present, it takes Primary (5h) and "gemini-weekly" takes Secondary (7d),
// with active "3p-weekly" in Tertiary. Snapshots without "gemini-5h" keep the
// legacy Primary=gemini-weekly / Secondary=3p-weekly layout.
func CollectAntigravityLimits(nowMs int64, opts CollectAntigravityLimitsOptions) ProviderLimits {
	const providerID = "agy"
	const label = "Antigravity"

	sessionsDir := opts.SessionsDir
	if sessionsDir == "" {
		stateDir := antigravity.StateDir()
		if stateDir == "" {
			note := "no home directory"
			return ProviderLimits{ProviderID: providerID, Label: label, Source: "none", FetchedAtMs: nowMs, Note: &note}
		}
		sessionsDir = antigravity.SessionsDir(stateDir)
	}

	snap, ok := antigravity.LatestFreshSnapshot(sessionsDir, nowMs)
	if !ok {
		note := "no statusLine observation yet — see docs/antigravity-contract.md"
		return ProviderLimits{ProviderID: providerID, Label: label, Source: "none", FetchedAtMs: nowMs, Note: &note, NoReadingYet: true}
	}

	pl := ProviderLimits{
		ProviderID:  providerID,
		Label:       label,
		Source:      "antigravity statusLine",
		FetchedAtMs: nowMs,
		// The Google login agy reported in its statusLine payload.
		Identity: snap.Email,
	}
	if snap.PlanTier != "" {
		plan := snap.PlanTier
		pl.PlanType = &plan
	}
	if w5h, ok := snap.Quota["gemini-5h"]; ok {
		pl.Primary = quotaLimitWindow(w5h, antigravityFiveHourWindowMinutes)
		if w7d, ok := snap.Quota["gemini-weekly"]; ok {
			pl.Secondary = quotaLimitWindow(w7d, antigravityWeeklyWindowMinutes)
		}
		if w3p, ok := snap.Quota["3p-weekly"]; ok && (w3p.RemainingFraction < 1 || parsePositiveResetUnix(w3p.ResetTime) != nil) {
			pl.Tertiary = quotaLimitWindow(w3p, antigravityWeeklyWindowMinutes)
		}
		return pl
	}
	if w, ok := snap.Quota["gemini-weekly"]; ok {
		pl.Primary = quotaLimitWindow(w, antigravityWeeklyWindowMinutes)
	}
	if w, ok := snap.Quota["3p-weekly"]; ok {
		pl.Secondary = quotaLimitWindow(w, antigravityWeeklyWindowMinutes)
	}
	return pl
}

func parsePositiveResetUnix(raw string) *int64 {
	if raw == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil || t.Unix() <= 0 {
		return nil
	}
	ts := t.Unix()
	return &ts
}

// quotaLimitWindow converts one statusLine quota bucket into a LimitWindow.
// ResetsAt is parsed from the bucket's own absolute reset_time rather than
// derived from a relative "seconds remaining" figure, which would only be
// accurate at the instant it was captured.
func quotaLimitWindow(w antigravity.QuotaWindow, windowMinutes int) *LimitWindow {
	used := (1 - w.RemainingFraction) * 100
	if used < 0 {
		used = 0
	}
	if used > 100 {
		used = 100
	}
	window := LimitWindow{UsedPercentage: used}
	minutes := windowMinutes
	window.WindowMinutes = &minutes
	window.ResetsAt = parsePositiveResetUnix(w.ResetTime)
	return &window
}
