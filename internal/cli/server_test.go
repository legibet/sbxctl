package cli

import (
	"testing"

	"github.com/legibet/sbxctl/internal/config"
)

func TestServerAddSecretResolution(t *testing.T) {
	tests := []struct {
		name       string
		envSecret  string
		args       []string
		wantSecret string
	}{
		{
			name:       "reads SBXCTL_SECRET when --secret is omitted",
			envSecret:  "env-secret",
			args:       []string{"server", "add", "home", "http://127.0.0.1:9090"},
			wantSecret: "env-secret",
		},
		{
			name:       "prefers explicit --secret over SBXCTL_SECRET",
			envSecret:  "env-secret",
			args:       []string{"server", "add", "home", "http://127.0.0.1:9090", "--secret", "flag-secret"},
			wantSecret: "flag-secret",
		},
		{
			name:       "clears secret with explicit empty --secret even when SBXCTL_SECRET is set",
			envSecret:  "env-secret",
			args:       []string{"server", "add", "home", "http://127.0.0.1:9090", "--secret", ""},
			wantSecret: "",
		},
		{
			name:       "uses empty secret when neither --secret nor SBXCTL_SECRET is set",
			envSecret:  "",
			args:       []string{"server", "add", "home", "http://127.0.0.1:9090"},
			wantSecret: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			t.Setenv("SBXCTL_SECRET", tt.envSecret)

			if _, err := executeCLI(t.Context(), tt.args...); err != nil {
				t.Fatalf("executeCLI(%v) error = %v", tt.args, err)
			}

			file, err := config.Load()
			if err != nil {
				t.Fatalf("config.Load() error = %v", err)
			}
			server, ok := file.Servers["home"]
			if !ok {
				t.Fatalf("saved servers = %v, want entry %q", file.Servers, "home")
			}
			if server.URL != "http://127.0.0.1:9090" {
				t.Errorf("URL = %q, want %q", server.URL, "http://127.0.0.1:9090")
			}
			if server.Secret != tt.wantSecret {
				t.Errorf("Secret = %q, want %q", server.Secret, tt.wantSecret)
			}
		})
	}
}
