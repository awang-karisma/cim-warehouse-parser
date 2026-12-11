package main

import (
	"strings"
	"testing"

	"github.com/awang-karisma/warehouse-parser/pkg/config"
)

func TestSheetsOAuthServerConfig(t *testing.T) {
	base := config.DefaultConfig()
	if _, enabled, err := sheetsOAuthConfig(&base); err != nil || enabled {
		t.Fatalf("blank config: enabled=%v err=%v", enabled, err)
	}
	base.GoogleClientID = "warehouse-client"
	base.SheetsOAuthClientID = "sheets-client"
	base.SheetsOAuthClientSecret = "sensitive-secret"
	base.SheetsOAuthRedirectURL = "http://localhost:3000/api/v1/sheets-connection/callback"
	base.SheetsOAuthEncryptionKey = strings.Repeat("ab", 32)
	if _, enabled, err := sheetsOAuthConfig(&base); err != nil || !enabled {
		t.Fatalf("valid config: enabled=%v err=%v", enabled, err)
	}
	tests := []struct {
		name   string
		modify func(*config.Config)
	}{
		{"missing secret", func(c *config.Config) { c.SheetsOAuthClientSecret = "" }},
		{"nonloopback HTTP", func(c *config.Config) {
			c.SheetsOAuthRedirectURL = "http://example.com/api/v1/sheets-connection/callback"
		}},
		{"wrong path", func(c *config.Config) { c.SheetsOAuthRedirectURL = "https://example.com/callback" }},
		{"invalid key", func(c *config.Config) { c.SheetsOAuthEncryptionKey = "sensitive-invalid-key" }},
		{"invalid spreadsheet", func(c *config.Config) { c.SpreadsheetID = " fixture " }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := base
			tt.modify(&c)
			_, _, err := sheetsOAuthConfig(&c)
			if err == nil {
				t.Fatal("expected error")
			}
			if strings.Contains(err.Error(), "sensitive") {
				t.Fatalf("secret in error: %v", err)
			}
		})
	}
}
