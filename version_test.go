package main

import (
	"encoding/json"
	"os"
	"regexp"
	"testing"
	"time"

	"sookit/internal/update"
)

// The legacy PyQt6 version rule: build.YYMMDD.rev (APP_VERSION) is shown to
// users and used as the release tag; packaging metadata (mygo.json) uses
// YYMMDD.rev without the build. prefix. All copies must stay in step.
func TestVersionFollowsLegacyDateRule(t *testing.T) {
	raw, err := os.ReadFile("mygo.json")
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatalf("mygo.json: %v", err)
	}
	if !regexp.MustCompile(`^\d{6}\.\d+$`).MatchString(cfg.Version) {
		t.Fatalf("mygo.json version = %q, want YYMMDD.rev", cfg.Version)
	}
	if _, err := time.Parse("060102", cfg.Version[:6]); err != nil {
		t.Fatalf("mygo.json version date %q invalid: %v", cfg.Version[:6], err)
	}
	if want := "build." + cfg.Version; appVersion != want {
		t.Fatalf("main.appVersion = %q, want %q (sync with mygo.json)", appVersion, want)
	}
	if update.DefaultCurrentVersion != appVersion {
		t.Fatalf("update.DefaultCurrentVersion = %q, want %q (sync with main.appVersion)", update.DefaultCurrentVersion, appVersion)
	}
	if !update.IsSemver(cfg.Version) {
		t.Fatalf("packaging version %q must stay a dotted numeric version", cfg.Version)
	}
	if !update.IsDateVersion(appVersion) {
		t.Fatalf("app version %q must stay build.YYMMDD.rev", appVersion)
	}
	// The asset name the Go updater expects must match the legacy release contract.
	if got := update.SetupAssetName(appVersion); got != "Sookit-Setup-"+cfg.Version+".exe" {
		t.Fatalf("SetupAssetName(%q) = %q", appVersion, got)
	}
}
