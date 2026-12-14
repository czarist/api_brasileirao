package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadRequiresPostgresURL(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	if _, err := Load(); err == nil {
		t.Fatal("empty DATABASE_URL was accepted")
	}
	t.Setenv("DATABASE_URL", "mysql://localhost/db")
	if _, err := Load(); err == nil {
		t.Fatal("non-postgres URL was accepted")
	}
	t.Setenv("DATABASE_URL", "postgres://user:secret@localhost/db")
	t.Setenv("SYNC_COMPETITION", "serie-b")
	if _, err := Load(); err == nil {
		t.Fatal("unknown competition was accepted")
	}
	t.Setenv("SYNC_COMPETITION", "brasileirao-serie-a")
	t.Setenv("SYNC_YEARS", "2026")
	if _, err := Load(); err == nil {
		t.Fatal("SYNC_YEARS was accepted")
	}
	t.Setenv("SYNC_YEARS", "all")
	t.Setenv("SYNC_COMPETITION", "brasileirao-serie-b,brasileirao-serie-c")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.SyncAllYears || cfg.SyncCompetition != "brasileirao-serie-b,brasileirao-serie-c" {
		t.Fatalf("competition config = %+v", cfg)
	}
	t.Setenv("SYNC_YEARS", "")
	t.Setenv("SYNC_COMPETITION", "brasileirao-serie-a")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SyncInterval.String() != "1h0m0s" || cfg.SourceBaseURL != "https://www.cbf.com.br" || cfg.SyncAllYears {
		t.Fatalf("defaults = %+v", cfg)
	}
	t.Setenv("SYNC_COMPETITION", "mineiro-modulo-i")
	if _, err := Load(); err != nil {
		t.Fatal(err)
	}
}

func TestLoadDotEnvDoesNotOverride(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, []byte("DATABASE_URL=postgres://from-file/db\nSYNC_YEAR=2026\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DATABASE_URL", "postgres://already/db")
	os.Unsetenv("SYNC_YEAR")
	LoadDotEnv(path)
	if os.Getenv("DATABASE_URL") != "postgres://already/db" {
		t.Fatalf("dotenv overrode DATABASE_URL: %s", os.Getenv("DATABASE_URL"))
	}
	if os.Getenv("SYNC_YEAR") != "2026" {
		t.Fatalf("SYNC_YEAR = %q", os.Getenv("SYNC_YEAR"))
	}
}

func TestQuotaAndPortalSettings(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:secret@localhost/db")
	t.Setenv("ANON_DAILY_LIMIT", "-1")
	if _, err := Load(); err == nil {
		t.Fatal("negative ANON_DAILY_LIMIT was accepted")
	}
	t.Setenv("ANON_DAILY_LIMIT", "0")
	cfg, err := Load()
	if err != nil || cfg.AnonDailyLimit != 0 || cfg.KeyDailyLimit != 1000 {
		t.Fatalf("limits = %+v %v", cfg, err)
	}
	if cfg.ValidatePortal() == nil {
		t.Fatal("portal without GitHub credentials was accepted")
	}
	t.Setenv("GITHUB_CLIENT_ID", "id")
	t.Setenv("GITHUB_CLIENT_SECRET", "secret")
	t.Setenv("PORTAL_PUBLIC_URL", "https://portal.example.com/")
	cfg, err = Load()
	if err != nil || cfg.ValidatePortal() != nil || !cfg.PortalCookieSecure || cfg.PortalPublicURL != "https://portal.example.com" {
		t.Fatalf("portal = %+v %v", cfg, err)
	}
	t.Setenv("PORTAL_COOKIE_SECURE", "false")
	cfg, _ = Load()
	if cfg.ValidatePortal() == nil {
		t.Fatal("insecure cookie on https was accepted")
	}
	t.Setenv("PORTAL_COOKIE_SECURE", "")
	t.Setenv("PORTAL_PUBLIC_URL", "https://portal.example.com/app")
	cfg, _ = Load()
	if cfg.ValidatePortal() == nil {
		t.Fatal("portal URL with a path was accepted")
	}
}
