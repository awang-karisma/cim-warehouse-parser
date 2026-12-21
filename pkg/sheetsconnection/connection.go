package sheetsconnection

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/awang-karisma/warehouse-parser/pkg/storage"
	"golang.org/x/oauth2"
	"google.golang.org/api/option"
	"google.golang.org/api/sheets/v4"
)

const grantKey = "sheets_oauth_grant"
const attemptKey = "sheets_oauth_attempt"
const spreadsheetKey = "sheets_spreadsheet_id"

type Operator struct {
	Access        storage.AccessContext
	ExpiresAt     time.Time
	SessionDigest [32]byte
}
type Result string

const (
	Connected           Result = "connected"
	Cancelled           Result = "cancelled"
	InvalidAttempt      Result = "invalid_attempt"
	SheetUnavailable    Result = "sheet_unavailable"
	AuthorizationFailed Result = "authorization_failed"
	// ExcelFile means consent succeeded but the chosen file is an Excel workbook that needs
	// Drive file access; nothing was installed.
	ExcelFile Result = "excel_file"
	// FileAccessGranted means the grant now includes drive.file; the spreadsheet is unchanged.
	FileAccessGranted Result = "file_access_granted"
	// FileAccessDenied means the user declined the drive.file scope; nothing changed.
	FileAccessDenied Result = "file_access_denied"
	// ReauthorizationRequired means Google issued no refresh token (the account already consented
	// earlier) and no saved authorization exists to extend; access must be removed in the Google account first.
	ReauthorizationRequired Result = "reauthorization_required"
)

// DefaultRevokeURL is Google's OAuth token revocation endpoint.
const DefaultRevokeURL = "https://oauth2.googleapis.com/revoke"

// DriveFileScope grants access only to files the user picks for this app (non-sensitive scope).
const DriveFileScope = "https://www.googleapis.com/auth/drive.file"

type Status string

const (
	NotConnected      Status = "not_connected"
	Saved             Status = "connected"
	ReconnectRequired Status = "reconnect_required"
)

// attempt binds one popup consent to the browser session that prepared it.
type attempt struct {
	State    [32]byte
	Session  [32]byte
	ClientID string
	Expires  time.Time
	Consumed bool
}

// grant is the sealed refresh credential. SpreadsheetID records the spreadsheet verified at consent;
// it does not restrict later spreadsheet changes, which are verified separately.
// Scopes lists the granted scopes; grants saved before scopes were recorded hold only Sheets read access.
type grant struct {
	RefreshToken, ClientID, SpreadsheetID string
	Scopes                                []string `json:",omitempty"`
}

func (g grant) fileAccess() bool {
	for _, s := range g.Scopes {
		if s == DriveFileScope {
			return true
		}
	}
	return false
}

type Connection struct {
	cfg         Config
	store       *storage.Storage
	ctx         context.Context
	options     []option.ClientOption
	mu          sync.Mutex
	cachedGrant string
	cached      *clients
}

func New(ctx context.Context, cfg Config, store *storage.Storage, opts ...option.ClientOption) (*Connection, error) {
	if store == nil {
		return nil, errors.New("missing Sheets connection storage")
	}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, &http.Client{Timeout: 15 * time.Second})
	return &Connection{cfg: cfg, store: store, ctx: ctx, options: opts}, nil
}

func (c *Connection) seal(key string, value any) (string, error) {
	b, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(c.cfg.EncryptionKey[:])
	if err != nil {
		return "", err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(aead.Seal(nonce, nonce, b, []byte("warehouse:v1:"+key))), nil
}
func (c *Connection) open(key, encoded string, value any) error {
	data, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return err
	}
	block, err := aes.NewCipher(c.cfg.EncryptionKey[:])
	if err != nil {
		return err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	if len(data) < aead.NonceSize() {
		return errors.New("invalid ciphertext")
	}
	plain, err := aead.Open(nil, data[:aead.NonceSize()], data[aead.NonceSize():], []byte("warehouse:v1:"+key))
	if err != nil {
		return err
	}
	return json.Unmarshal(plain, value)
}
func (c *Connection) decodeGrant(raw string) (grant, error) {
	var g grant
	if err := c.open(grantKey, raw, &g); err != nil {
		return g, err
	}
	if g.RefreshToken == "" || g.ClientID != c.cfg.OAuth.ClientID {
		return g, errors.New("invalid grant")
	}
	return g, nil
}
func (c *Connection) Status(ctx context.Context) (Status, error) {
	raw, err := c.store.ReadSheetsOAuthGrant(ctx)
	if err != nil {
		return "", err
	}
	if raw == "" {
		return NotConnected, nil
	}
	if _, err = c.decodeGrant(raw); err != nil {
		return ReconnectRequired, nil
	}
	return Saved, nil
}

// Attempt is the one-use state the browser passes to Google's popup code client.
type Attempt struct {
	ClientID  string    `json:"client_id"`
	State     string    `json:"state"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Start prepares a popup consent bound to the operator's session. The browser fetches it ahead of the
// click so Google's popup opens directly from the user gesture; a newer attempt replaces an older one.
func (c *Connection) Start(ctx context.Context, op Operator) (Attempt, error) {
	state := oauth2.GenerateVerifier()
	a := attempt{State: sha256.Sum256([]byte(state)), Session: op.SessionDigest, ClientID: c.cfg.OAuth.ClientID, Expires: time.Now().Add(10 * time.Minute)}
	raw, err := c.seal(attemptKey, a)
	if err != nil {
		return Attempt{}, err
	}
	err = c.store.EditSheetsOAuthRecords(ctx, op.Access, op.ExpiresAt, true, func(r storage.SheetsOAuthRecords) (storage.SheetsOAuthRecords, error) {
		r.Attempt = raw
		return r, nil
	})
	if err != nil {
		return Attempt{}, err
	}
	return Attempt{ClientID: c.cfg.OAuth.ClientID, State: state, ExpiresAt: a.Expires}, nil
}

// CompleteInput is the popup outcome. RedirectURI is the calling page's origin, which Google requires
// for exchanging popup codes. Spreadsheet optionally selects a new source (URL or ID); FileAccess marks
// an incremental drive.file request, which never changes the spreadsheet.
type CompleteInput struct {
	State, Code, Error, RedirectURI, Spreadsheet string
	FileAccess                                   bool
}

var errInvalidAttempt = errors.New("invalid attempt")

// Complete consumes the attempt, exchanges the code, verifies access with the credential that will be
// saved, and installs it. Google issues a refresh token only on first consent; without one, the saved
// grant's refresh token is reused once it proves to carry the needed scopes and access.
func (c *Connection) Complete(ctx context.Context, op Operator, in CompleteInput) (Result, error) {
	target := ""
	if !in.FileAccess && strings.TrimSpace(in.Spreadsheet) != "" {
		id, err := ParseSpreadsheetRef(in.Spreadsheet)
		if err != nil {
			return "", err
		}
		target = id
	}
	var consumed, current, savedRaw string
	stateHash := sha256.Sum256([]byte(in.State))
	err := c.store.EditSheetsOAuthRecords(ctx, op.Access, op.ExpiresAt, true, func(r storage.SheetsOAuthRecords) (storage.SheetsOAuthRecords, error) {
		var a attempt
		if in.State == "" || r.Attempt == "" || c.open(attemptKey, r.Attempt, &a) != nil || a.Consumed || !time.Now().Before(a.Expires) || a.ClientID != c.cfg.OAuth.ClientID || subtle.ConstantTimeCompare(a.State[:], stateHash[:]) != 1 || subtle.ConstantTimeCompare(a.Session[:], op.SessionDigest[:]) != 1 {
			return r, errInvalidAttempt
		}
		a.Consumed = true
		var e error
		if consumed, e = c.seal(attemptKey, a); e != nil {
			return r, e
		}
		r.Attempt = consumed
		savedRaw, current = r.Grant, c.effective(r.Spreadsheet)
		return r, nil
	})
	if errors.Is(err, errInvalidAttempt) {
		return InvalidAttempt, nil
	}
	if err != nil {
		return "", err
	}
	if in.Error == "access_denied" {
		return Cancelled, nil
	}
	if in.Error != "" || in.Code == "" {
		return AuthorizationFailed, nil
	}
	conf := c.cfg.OAuth
	conf.RedirectURL = in.RedirectURI
	token, err := conf.Exchange(c.ctx, in.Code)
	if err != nil || token == nil || !token.Valid() {
		return AuthorizationFailed, nil
	}
	saved, savedErr := c.decodeGrant(savedRaw)
	hadGrant := savedRaw != "" && savedErr == nil
	fresh := token.RefreshToken
	// A fresh refresh token that is not kept is revoked when nothing else is saved, so the next
	// consent issues a new one. With a saved grant it may belong to the same account: never revoke then.
	discard := func(result Result) (Result, error) {
		if fresh != "" && !hadGrant {
			c.revoke(fresh)
		}
		return result, nil
	}
	g := grant{RefreshToken: fresh, ClientID: c.cfg.OAuth.ClientID}
	access := token
	if fresh == "" {
		if !hadGrant {
			return ReauthorizationRequired, nil
		}
		refreshed, err := c.cfg.OAuth.TokenSource(c.ctx, &oauth2.Token{RefreshToken: saved.RefreshToken}).Token()
		if err != nil || !refreshed.Valid() {
			return ReauthorizationRequired, nil
		}
		g.RefreshToken, access = saved.RefreshToken, refreshed
	}
	scopes, ok := grantedScopes(access, in.FileAccess)
	if !ok {
		return discard(AuthorizationFailed)
	}
	g.Scopes = scopes
	if in.FileAccess && !g.fileAccess() {
		return discard(FileAccessDenied)
	}
	cl, err := c.newClients(oauth2.StaticTokenSource(access), g.fileAccess())
	if err != nil {
		return discard(SheetUnavailable)
	}
	result := Connected
	spreadsheet := current
	if in.FileAccess {
		// Consent may pick another Google account: never replace a grant that cannot read the current source.
		if hadGrant && c.verify(ctx, cl, current).Result != VerdictOK {
			return discard(SheetUnavailable)
		}
		result = FileAccessGranted
	} else {
		if target != "" {
			spreadsheet = target
		}
		verdict := c.verifySpreadsheetAccess(ctx, cl, spreadsheet)
		switch verdict {
		case VerdictOK:
		case VerdictExcelNeedsAccess, VerdictExcelNeedsPick:
			return discard(ExcelFile)
		default:
			return discard(SheetUnavailable)
		}
	}
	g.SpreadsheetID = spreadsheet
	encrypted, err := c.seal(grantKey, g)
	if err != nil {
		return "", err
	}
	err = c.store.EditSheetsOAuthRecords(ctx, op.Access, op.ExpiresAt, true, func(r storage.SheetsOAuthRecords) (storage.SheetsOAuthRecords, error) {
		if r.Attempt != consumed || r.Grant != savedRaw {
			return r, errInvalidAttempt
		}
		r.Grant = encrypted
		r.Attempt = ""
		r.Spreadsheet = c.stored(spreadsheet)
		return r, nil
	})
	if errors.Is(err, errInvalidAttempt) {
		return discard(InvalidAttempt)
	}
	if err != nil {
		return "", err
	}
	return result, nil
}

// grantedScopes returns the scopes Google reports for token, accepting only Sheets read access and,
// optionally, drive.file. Without a scope report the requested scopes are assumed.
func grantedScopes(token *oauth2.Token, requestedFileAccess bool) ([]string, bool) {
	raw, _ := token.Extra("scope").(string)
	if raw == "" {
		if requestedFileAccess {
			return []string{sheets.SpreadsheetsReadonlyScope, DriveFileScope}, true
		}
		return []string{sheets.SpreadsheetsReadonlyScope}, true
	}
	var scopes []string
	hasSheets := false
	for _, s := range strings.Fields(raw) {
		switch s {
		case sheets.SpreadsheetsReadonlyScope:
			hasSheets = true
		case DriveFileScope:
		default:
			return nil, false
		}
		scopes = append(scopes, s)
	}
	return scopes, hasSheets
}

// revoke asks Google to revoke a refresh token (best effort). Revoking ends the account's grant to
// this client, so the next consent issues a new refresh token.
func (c *Connection) revoke(refreshToken string) {
	endpoint := c.cfg.RevokeURL
	if endpoint == "" {
		endpoint = DefaultRevokeURL
	}
	ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(url.Values{"token": {refreshToken}}.Encode()))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req); err == nil {
		_ = res.Body.Close()
	}
}

// Disconnect removes the saved authorization, revokes it at Google, and keeps the mirror and the
// selected spreadsheet.
func (c *Connection) Disconnect(ctx context.Context, op Operator) error {
	var removed string
	err := c.store.EditSheetsOAuthRecords(ctx, op.Access, op.ExpiresAt, false, func(r storage.SheetsOAuthRecords) (storage.SheetsOAuthRecords, error) {
		removed = r.Grant
		// The selected spreadsheet survives disconnect so reconnecting targets the same source.
		return storage.SheetsOAuthRecords{Spreadsheet: r.Spreadsheet}, nil
	})
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.cachedGrant = ""
	c.cached = nil
	c.mu.Unlock()
	if g, err := c.decodeGrant(removed); removed != "" && err == nil {
		c.revoke(g.RefreshToken)
	}
	return nil
}
