package main

import (
	"encoding/hex"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/awang-karisma/warehouse-parser/pkg/config"
	"github.com/awang-karisma/warehouse-parser/pkg/sheetsconnection"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"google.golang.org/api/sheets/v4"
)

var spreadsheetIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func sheetsOAuthConfig(cfg *config.Config) (sheetsconnection.Config, bool, error) {
	var result sheetsconnection.Config
	id := strings.TrimSpace(cfg.SheetsOAuthClientID)
	secret := strings.TrimSpace(cfg.SheetsOAuthClientSecret)
	redirect := strings.TrimSpace(cfg.SheetsOAuthRedirectURL)
	key := strings.TrimSpace(cfg.SheetsOAuthEncryptionKey)
	if id == "" && secret == "" && redirect == "" && key == "" {
		return result, false, nil
	}
	for _, field := range []struct{ name, value string }{
		{"SHEETS_OAUTH_CLIENT_ID", id}, {"SHEETS_OAUTH_CLIENT_SECRET", secret},
		{"SHEETS_OAUTH_REDIRECT_URL", redirect}, {"SHEETS_OAUTH_ENCRYPTION_KEY", key},
		{"GOOGLE_CLIENT_ID", strings.TrimSpace(cfg.GoogleClientID)},
	} {
		if field.value == "" {
			return result, false, fmt.Errorf("%s is required", field.name)
		}
	}
	decoded, err := hex.DecodeString(key)
	if err != nil || len(decoded) != 32 {
		return result, false, fmt.Errorf("invalid SHEETS_OAUTH_ENCRYPTION_KEY")
	}
	if !spreadsheetIDPattern.MatchString(cfg.SpreadsheetID) {
		return result, false, fmt.Errorf("invalid SPREADSHEET_ID")
	}
	u, err := url.Parse(redirect)
	if err != nil || u.Hostname() == "" || u.User != nil || u.EscapedPath() != "/api/v1/sheets-connection/callback" || u.RawQuery != "" || u.ForceQuery || strings.Contains(redirect, "#") || (u.Scheme != "https" && !(u.Scheme == "http" && (strings.EqualFold(u.Hostname(), "localhost") || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))) {
		return result, false, fmt.Errorf("invalid SHEETS_OAUTH_REDIRECT_URL")
	}
	copy(result.EncryptionKey[:], decoded)
	result.OAuth = oauth2.Config{ClientID: id, ClientSecret: secret, RedirectURL: redirect, Endpoint: google.Endpoint, Scopes: []string{sheets.SpreadsheetsReadonlyScope}}
	result.SpreadsheetID, result.SheetName, result.POSheetName = cfg.SpreadsheetID, cfg.SheetName, cfg.POSheetName
	return result, true, nil
}
