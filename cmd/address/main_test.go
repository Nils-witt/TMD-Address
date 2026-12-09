package main

import (
	"log/slog"
	"maps"
	"slices"
	"testing"

	"nilswitt.dev/tmd-kit/logging"
)

func TestOIDCOptions(t *testing.T) {
	tests := []struct {
		name         string
		env          map[string]string
		wantClientID string
		wantReaders  []string
		wantErr      bool
	}{
		{
			name:         "logout audience is the client",
			env:          map[string]string{"OIDC_CLIENT_ID": "address-ui"},
			wantClientID: "address-ui",
			wantReaders:  []string{},
		},
		{
			name:         "OIDC_LOGOUT_AUDIENCE wins",
			env:          map[string]string{"OIDC_CLIENT_ID": "address-ui", "OIDC_LOGOUT_AUDIENCE": "other"},
			wantClientID: "other",
			wantReaders:  []string{},
		},
		{
			name:        "read-only issuers",
			env:         map[string]string{"OIDC_READONLY_ISSUER_URLS": "https://a.example/, https://b.example/"},
			wantReaders: []string{"https://a.example/", "https://b.example/"},
		},
		{name: "no issuer", env: map[string]string{"OIDC_ISSUER_URL": ""}, wantErr: true},
		{name: "no audience", env: map[string]string{"OIDC_AUDIENCE": ""}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base := map[string]string{
				"OIDC_ISSUER_URL": "https://auth.example/", "OIDC_AUDIENCE": "address-serv",
				"OIDC_CLIENT_ID": "", "OIDC_LOGOUT_AUDIENCE": "", "OIDC_READONLY_ISSUER_URLS": "",
			}
			maps.Copy(base, tt.env)

			for k, v := range base {
				t.Setenv(k, v)
			}

			opts, err := oidcOptions()
			if tt.wantErr {
				if err == nil {
					t.Fatal("want an error")
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if opts.Issuer != "https://auth.example/" || opts.Audience != "address-serv" {
				t.Errorf("issuer %q, audience %q", opts.Issuer, opts.Audience)
			}

			if opts.ClientID != tt.wantClientID {
				t.Errorf("ClientID = %q, want %q", opts.ClientID, tt.wantClientID)
			}

			if !slices.Equal(opts.ReadOnlyIssuers, tt.wantReaders) {
				t.Errorf("ReadOnlyIssuers = %q, want %q", opts.ReadOnlyIssuers, tt.wantReaders)
			}
		})
	}
}

func TestLoggingConfig(t *testing.T) {
	tests := []struct {
		name, level, format string
		want                logging.Config
		wantErr             bool
	}{
		{name: "defaults", want: logging.Config{Level: slog.LevelInfo, Format: logging.FormatJSON}},
		{name: "debug text", level: "debug", format: "text", want: logging.Config{Level: slog.LevelDebug, Format: logging.FormatText}},
		{name: "bad level", level: "loud", wantErr: true},
		{name: "bad format", format: "xml", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("LOG_LEVEL", tt.level)
			t.Setenv("LOG_FORMAT", tt.format)

			got, err := loggingConfig()
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, want error %t", err, tt.wantErr)
			}

			if !tt.wantErr && got != tt.want {
				t.Errorf("config = %+v, want %+v", got, tt.want)
			}
		})
	}
}
