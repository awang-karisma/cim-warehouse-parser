package main

import (
	"encoding/hex"
	"fmt"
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
	key := strings.TrimSpace(cfg.SheetsOAuthEncryptionKey)
	if id == "" && secret == "" && key == "" {
		return result, false, nil
	}
	for _, field := range []struct{ name, value string }{
		{"SHEETS_OAUTH_CLIENT_ID", id}, {"SHEETS_OAUTH_CLIENT_SECRET", secret},
		{"SHEETS_OAUTH_ENCRYPTION_KEY", key},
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
	copy(result.EncryptionKey[:], decoded)
	result.OAuth = oauth2.Config{ClientID: id, ClientSecret: secret, Endpoint: google.Endpoint, Scopes: []string{sheets.SpreadsheetsReadonlyScope}}
	result.SpreadsheetID, result.SheetName, result.POSheetName = cfg.SpreadsheetID, cfg.SheetName, cfg.POSheetName
	result.PickerAPIKey = strings.TrimSpace(cfg.SheetsPickerAPIKey)
	return result, true, nil
}
