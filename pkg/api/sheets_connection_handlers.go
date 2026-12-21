package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"

	"github.com/awang-karisma/warehouse-parser/pkg/config"
	"github.com/awang-karisma/warehouse-parser/pkg/sheetsconnection"
	"github.com/awang-karisma/warehouse-parser/pkg/storage"
	"github.com/gofiber/fiber/v3"
)

func sheetsError(err error) error {
	switch {
	case errors.Is(err, storage.ErrUnauthenticated):
		return fiber.NewError(fiber.StatusUnauthorized, "authentication required")
	case errors.Is(err, storage.ErrForbidden):
		return fiber.NewError(fiber.StatusForbidden, "insufficient permissions")
	default:
		return fiber.NewError(fiber.StatusServiceUnavailable, "Google Sheets connection unavailable")
	}
}

// sheetsSameOrigin guards the Sheets connection's state-changing and token-bearing requests. The
// X-Requested-With header (Google's recommendation for popup code exchange) forces a CORS preflight,
// which credentialed cross-site requests cannot pass; the browser's Origin must also be this site,
// confirmed by Sec-Fetch-Site or by matching the request's own scheme and host.
func sheetsSameOrigin(c fiber.Ctx) bool {
	origin := c.Get(fiber.HeaderOrigin)
	if origin == "" || c.Get(fiber.HeaderXRequestedWith) != "XmlHttpRequest" {
		return false
	}
	switch c.Get("Sec-Fetch-Site") {
	case "same-origin":
		return true
	case "":
		return strings.EqualFold(origin, c.Scheme()+"://"+c.Host())
	default:
		return false
	}
}

func sheetsOperator(c fiber.Ctx) sheetsconnection.Operator {
	a := accessFromContext(c.Context())
	return sheetsconnection.Operator{Access: a.identity, ExpiresAt: a.expiresAt, SessionDigest: sha256.Sum256([]byte(c.Cookies("warehouse_session")))}
}

// Where sync reads orders while the Settings Sheets connection is disabled.
const (
	SheetsFallbackServiceAccount = "service_account"
	SheetsFallbackAPIKey         = "api_key"
	SheetsFallbackCSV            = "csv"
)

// SheetsMissingSettings names the environment variables still needed to enable the Sheets connection
// in Settings. Names only: values are never reported.
func SheetsMissingSettings(cfg *config.Config) []string {
	missing := []string{}
	if cfg == nil {
		return []string{"SHEETS_OAUTH_CLIENT_ID", "SHEETS_OAUTH_CLIENT_SECRET", "SHEETS_OAUTH_ENCRYPTION_KEY", "GOOGLE_CLIENT_ID"}
	}
	for _, v := range []struct{ name, value string }{
		{"SHEETS_OAUTH_CLIENT_ID", cfg.SheetsOAuthClientID},
		{"SHEETS_OAUTH_CLIENT_SECRET", cfg.SheetsOAuthClientSecret},
		{"SHEETS_OAUTH_ENCRYPTION_KEY", cfg.SheetsOAuthEncryptionKey},
		{"GOOGLE_CLIENT_ID", cfg.GoogleClientID},
	} {
		if strings.TrimSpace(v.value) == "" {
			missing = append(missing, v.name)
		}
	}
	return missing
}

func (s *Server) handleSheetsStatus(c fiber.Ctx) error {
	if s.sheetsConnection == nil {
		fallback := s.sheetsFallback
		if fallback == "" {
			fallback = SheetsFallbackCSV
		}
		return c.JSON(fiber.Map{"state": "disabled", "missing": SheetsMissingSettings(s.appConfig), "fallback": fallback})
	}
	state, err := s.sheetsConnection.Status(c.Context())
	if err != nil {
		return sheetsError(err)
	}
	id, err := s.sheetsConnection.SpreadsheetID(c.Context())
	if err != nil {
		return sheetsError(err)
	}
	fileAccess, err := s.sheetsConnection.FileAccess(c.Context())
	if err != nil {
		return sheetsError(err)
	}
	return c.JSON(fiber.Map{"state": state, "spreadsheet_id": id, "spreadsheet_is_default": id == s.sheetsConnection.DefaultSpreadsheetID(), "file_access": fileAccess})
}

type sheetsRequestBody struct {
	Spreadsheet string `json:"spreadsheet"`
}

// decodeSheetsBody reads a small strict JSON body. An empty body yields the zero value when optional.
func decodeSheetsBody(c fiber.Ctx, optional bool) (sheetsRequestBody, error) {
	var input sheetsRequestBody
	body := bytes.TrimSpace(c.Body())
	if len(body) == 0 && optional {
		return input, nil
	}
	if len(body) > 4096 {
		return input, fiber.NewError(fiber.StatusRequestEntityTooLarge, "request body too large")
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.More() {
		return input, fiber.NewError(fiber.StatusBadRequest, "invalid request body")
	}
	return input, nil
}

// sheetsSpreadsheetInput reads the required {"spreadsheet": "<URL or ID>"} body.
func sheetsSpreadsheetInput(c fiber.Ctx) (string, error) {
	input, err := decodeSheetsBody(c, false)
	if err != nil {
		return "", err
	}
	if input.Spreadsheet == "" {
		return "", fiber.NewError(fiber.StatusBadRequest, sheetsconnection.ErrInvalidSpreadsheet.Error())
	}
	return input.Spreadsheet, nil
}

func sheetsSpreadsheetError(err error) error {
	if errors.Is(err, sheetsconnection.ErrInvalidSpreadsheet) {
		return fiber.NewError(fiber.StatusBadRequest, err.Error())
	}
	return sheetsError(err)
}

// handleSheetsSpreadsheetCheck verifies access to a spreadsheet with the saved grant without saving it.
func (s *Server) handleSheetsSpreadsheetCheck(c fiber.Ctx) error {
	if s.sheetsConnection == nil {
		return fiber.ErrNotFound
	}
	if !sheetsSameOrigin(c) {
		return fiber.ErrForbidden
	}
	input, err := sheetsSpreadsheetInput(c)
	if err != nil {
		return err
	}
	v, err := s.sheetsConnection.Check(c.Context(), input)
	if err != nil {
		return sheetsSpreadsheetError(err)
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(v)
}

// handleSheetsSpreadsheetSave re-verifies a spreadsheet and saves it as the sync source when usable.
func (s *Server) handleSheetsSpreadsheetSave(c fiber.Ctx) error {
	if s.sheetsConnection == nil {
		return fiber.ErrNotFound
	}
	if s.worker == nil {
		return sheetsError(nil)
	}
	if !sheetsSameOrigin(c) {
		return fiber.ErrForbidden
	}
	input, err := sheetsSpreadsheetInput(c)
	if err != nil {
		return err
	}
	v, err := s.sheetsConnection.SetSpreadsheet(c.Context(), sheetsOperator(c), input)
	if err != nil {
		return sheetsSpreadsheetError(err)
	}
	if v.Result == sheetsconnection.VerdictOK {
		s.worker.RequestImmediateSync()
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(v)
}

type sheetsTabsBody struct {
	PrimarySheet       string `json:"primary_sheet"`
	PurchaseOrderSheet string `json:"purchase_order_sheet"`
}

func decodeSheetsTabsBody(c fiber.Ctx) (sheetsTabsBody, error) {
	var input sheetsTabsBody
	body := bytes.TrimSpace(c.Body())
	if len(body) == 0 || len(body) > 4096 {
		return input, fiber.NewError(fiber.StatusBadRequest, "invalid request body")
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.More() {
		return input, fiber.NewError(fiber.StatusBadRequest, "invalid request body")
	}
	return input, nil
}

// handleSheetsTabs lists the available tabs in the saved spreadsheet. Listing never reauthenticates.
func (s *Server) handleSheetsTabs(c fiber.Ctx) error {
	if s.sheetsConnection == nil {
		return fiber.ErrNotFound
	}
	catalog, err := s.sheetsConnection.AvailableSheets(c.Context())
	if err != nil {
		return sheetsError(err)
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(catalog)
}

// handleSheetsTabsSave verifies and saves tab names using the existing grant; OAuth is never invoked.
func (s *Server) handleSheetsTabsSave(c fiber.Ctx) error {
	if s.sheetsConnection == nil {
		return fiber.ErrNotFound
	}
	if s.worker == nil {
		return sheetsError(nil)
	}
	if !sheetsSameOrigin(c) {
		return fiber.ErrForbidden
	}
	input, err := decodeSheetsTabsBody(c)
	if err != nil {
		return err
	}
	catalog, err := s.sheetsConnection.SetSheetNames(c.Context(), sheetsOperator(c), input.PrimarySheet, input.PurchaseOrderSheet)
	if errors.Is(err, sheetsconnection.ErrInvalidSheetSelection) {
		return fiber.NewError(fiber.StatusBadRequest, err.Error())
	}
	if err != nil {
		return sheetsError(err)
	}
	if catalog.Result == sheetsconnection.VerdictOK {
		s.worker.RequestImmediateSync()
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(catalog)
}

// handleSheetsStart prepares a one-use popup consent bound to the session.
func (s *Server) handleSheetsStart(c fiber.Ctx) error {
	if s.sheetsConnection == nil {
		return fiber.ErrNotFound
	}
	if s.worker == nil {
		return sheetsError(nil)
	}
	if !sheetsSameOrigin(c) {
		return fiber.ErrForbidden
	}
	attempt, err := s.sheetsConnection.Start(c.Context(), sheetsOperator(c))
	if err != nil {
		return sheetsError(err)
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(attempt)
}

func (s *Server) handleSheetsDisconnect(c fiber.Ctx) error {
	if s.sheetsConnection == nil {
		return fiber.ErrNotFound
	}
	if !sheetsSameOrigin(c) {
		return fiber.ErrForbidden
	}
	if err := s.sheetsConnection.Disconnect(c.Context(), sheetsOperator(c)); err != nil {
		return sheetsError(err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// handleSheetsComplete receives the popup outcome, exchanges the code with the page origin as the
// redirect URI (as Google requires for popup mode), and installs the authorization.
func (s *Server) handleSheetsComplete(c fiber.Ctx) error {
	if s.sheetsConnection == nil {
		return fiber.ErrNotFound
	}
	if s.worker == nil {
		return sheetsError(nil)
	}
	if !sheetsSameOrigin(c) {
		return fiber.ErrForbidden
	}
	body := bytes.TrimSpace(c.Body())
	if len(body) > 8192 {
		return fiber.NewError(fiber.StatusRequestEntityTooLarge, "request body too large")
	}
	var input struct {
		State       string `json:"state"`
		Code        string `json:"code"`
		Error       string `json:"error"`
		Spreadsheet string `json:"spreadsheet"`
		FileAccess  bool   `json:"file_access"`
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.More() || input.State == "" || (input.Code == "") == (input.Error == "") {
		return fiber.NewError(fiber.StatusBadRequest, "invalid request body")
	}
	result, err := s.sheetsConnection.Complete(c.Context(), sheetsOperator(c), sheetsconnection.CompleteInput{
		State: input.State, Code: input.Code, Error: input.Error, RedirectURI: c.Get(fiber.HeaderOrigin),
		Spreadsheet: input.Spreadsheet, FileAccess: input.FileAccess,
	})
	if err != nil {
		return sheetsSpreadsheetError(err)
	}
	if result == sheetsconnection.Connected {
		s.worker.RequestImmediateSync()
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(fiber.Map{"result": result})
}

// handleSheetsPickerSession issues a short-lived access token for Google's file picker, so an
// operator can share one Excel file with the app (drive.file). The refresh token stays on the server.
func (s *Server) handleSheetsPickerSession(c fiber.Ctx) error {
	if s.sheetsConnection == nil {
		return fiber.ErrNotFound
	}
	if !sheetsSameOrigin(c) {
		return fiber.ErrForbidden
	}
	session, err := s.sheetsConnection.PickerSession(c.Context())
	if errors.Is(err, sheetsconnection.ErrNoFileAccess) {
		return fiber.NewError(fiber.StatusConflict, err.Error())
	}
	if err != nil {
		return sheetsError(err)
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(session)
}
