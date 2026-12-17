// Package sheetsconnection manages the server's shared Sheets authorization.
package sheetsconnection

import "golang.org/x/oauth2"

// Config contains the deployment-bound Sheets authorization settings.
type Config struct {
	OAuth                                 oauth2.Config
	EncryptionKey                         [32]byte
	SpreadsheetID, SheetName, POSheetName string
	// PickerAPIKey is an optional browser API key for Google's file picker.
	PickerAPIKey string
	// RevokeURL overrides Google's token revocation endpoint (tests).
	RevokeURL string
}
