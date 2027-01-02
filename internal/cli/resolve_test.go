package cli

import (
	"errors"
	"testing"

	"github.com/legibet/sbxctl/internal/config"
)

func TestResolveEndpoint(t *testing.T) {
	savedFile := &config.File{
		Current: "home",
		Servers: map[string]config.Server{
			"home": {
				URL:    "http://127.0.0.1:9090",
				Secret: "saved-secret",
			},
			"nosecret": {
				URL: "http://127.0.0.1:9091",
			},
		},
	}

	tests := []struct {
		name       string
		flags      rootFlags
		envURL     string
		envServer  string
		envSecret  string
		file       *config.File
		wantURL    string
		wantSecret string
		wantName   string
	}{
		{
			name:       "url flag falls back to SBXCTL_SECRET",
			flags:      rootFlags{URL: "http://127.0.0.1:8080", urlSet: true},
			envSecret:  "env-secret",
			file:       savedFile,
			wantURL:    "http://127.0.0.1:8080",
			wantSecret: "env-secret",
		},
		{
			name:       "url flag prefers explicit --secret over SBXCTL_SECRET",
			flags:      rootFlags{URL: "http://127.0.0.1:8080", urlSet: true, Secret: "flag-secret", secretSet: true},
			envSecret:  "env-secret",
			file:       savedFile,
			wantURL:    "http://127.0.0.1:8080",
			wantSecret: "flag-secret",
		},
		{
			name:       "url flag with explicit empty --secret clears SBXCTL_SECRET",
			flags:      rootFlags{URL: "http://127.0.0.1:8080", urlSet: true, Secret: "", secretSet: true},
			envSecret:  "env-secret",
			file:       savedFile,
			wantURL:    "http://127.0.0.1:8080",
			wantSecret: "",
		},
		{
			name:       "url flag with no secret flag or env uses empty secret",
			flags:      rootFlags{URL: "http://127.0.0.1:8080", urlSet: true},
			file:       savedFile,
			wantURL:    "http://127.0.0.1:8080",
			wantSecret: "",
		},
		{
			name:       "SBXCTL_URL falls back to SBXCTL_SECRET",
			envURL:     "http://127.0.0.1:8081",
			envSecret:  "env-secret",
			file:       savedFile,
			wantURL:    "http://127.0.0.1:8081",
			wantSecret: "env-secret",
		},
		{
			name:       "SBXCTL_URL prefers explicit --secret over SBXCTL_SECRET",
			flags:      rootFlags{Secret: "flag-secret", secretSet: true},
			envURL:     "http://127.0.0.1:8081",
			envSecret:  "env-secret",
			file:       savedFile,
			wantURL:    "http://127.0.0.1:8081",
			wantSecret: "flag-secret",
		},
		{
			name:       "SBXCTL_URL with explicit empty --secret clears SBXCTL_SECRET",
			flags:      rootFlags{Secret: "", secretSet: true},
			envURL:     "http://127.0.0.1:8081",
			envSecret:  "env-secret",
			file:       savedFile,
			wantURL:    "http://127.0.0.1:8081",
			wantSecret: "",
		},
		{
			name:       "server flag keeps saved secret even when SBXCTL_SECRET is set",
			flags:      rootFlags{Server: "home", serverSet: true},
			envSecret:  "env-secret",
			file:       savedFile,
			wantName:   "home",
			wantURL:    "http://127.0.0.1:9090",
			wantSecret: "saved-secret",
		},
		{
			name:       "server flag keeps empty saved secret even when SBXCTL_SECRET is set",
			flags:      rootFlags{Server: "nosecret", serverSet: true},
			envSecret:  "env-secret",
			file:       savedFile,
			wantName:   "nosecret",
			wantURL:    "http://127.0.0.1:9091",
			wantSecret: "",
		},
		{
			name:       "server flag overrides saved secret with explicit --secret",
			flags:      rootFlags{Server: "home", serverSet: true, Secret: "flag-secret", secretSet: true},
			envSecret:  "env-secret",
			file:       savedFile,
			wantName:   "home",
			wantURL:    "http://127.0.0.1:9090",
			wantSecret: "flag-secret",
		},
		{
			name:       "server flag clears saved secret with explicit empty --secret",
			flags:      rootFlags{Server: "home", serverSet: true, Secret: "", secretSet: true},
			envSecret:  "env-secret",
			file:       savedFile,
			wantName:   "home",
			wantURL:    "http://127.0.0.1:9090",
			wantSecret: "",
		},
		{
			name:       "SBXCTL_SERVER keeps saved secret even when SBXCTL_SECRET is set",
			envServer:  "home",
			envSecret:  "env-secret",
			file:       savedFile,
			wantName:   "home",
			wantURL:    "http://127.0.0.1:9090",
			wantSecret: "saved-secret",
		},
		{
			name:       "current server keeps saved secret even when SBXCTL_SECRET is set",
			envSecret:  "env-secret",
			file:       savedFile,
			wantName:   "home",
			wantURL:    "http://127.0.0.1:9090",
			wantSecret: "saved-secret",
		},
		{
			name:       "current server overrides saved secret with explicit --secret",
			flags:      rootFlags{Secret: "flag-secret", secretSet: true},
			envSecret:  "env-secret",
			file:       savedFile,
			wantName:   "home",
			wantURL:    "http://127.0.0.1:9090",
			wantSecret: "flag-secret",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("SBXCTL_URL", tt.envURL)
			t.Setenv("SBXCTL_SERVER", tt.envServer)
			t.Setenv("SBXCTL_SECRET", tt.envSecret)

			got, err := resolveEndpoint(tt.flags, tt.file)
			if err != nil {
				t.Fatalf("resolveEndpoint() error = %v", err)
			}
			if got.Name != tt.wantName {
				t.Errorf("Name = %q, want %q", got.Name, tt.wantName)
			}
			if got.URL != tt.wantURL {
				t.Errorf("URL = %q, want %q", got.URL, tt.wantURL)
			}
			if got.Secret != tt.wantSecret {
				t.Errorf("Secret = %q, want %q", got.Secret, tt.wantSecret)
			}
		})
	}
}

func TestResolveEndpointErrors(t *testing.T) {
	t.Setenv("SBXCTL_URL", "")
	t.Setenv("SBXCTL_SERVER", "")
	t.Setenv("SBXCTL_SECRET", "")

	emptyFile := &config.File{Servers: map[string]config.Server{}}

	_, err := resolveEndpoint(rootFlags{URL: "http://127.0.0.1:8080", urlSet: true, Server: "home", serverSet: true}, emptyFile)
	if _, ok := errors.AsType[*UsageError](err); !ok {
		t.Fatalf("--url and --server: error = %v (%T), want *UsageError", err, err)
	}

	_, err = resolveEndpoint(rootFlags{}, emptyFile)
	if !errors.Is(err, errNoServer) {
		t.Fatalf("no selection: error = %v, want errNoServer", err)
	}
}
