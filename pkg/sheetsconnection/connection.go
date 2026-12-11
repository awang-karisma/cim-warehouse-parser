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
	"fmt"
	"io"
	"net"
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
)

type Status string

const (
	NotConnected      Status = "not_connected"
	Saved             Status = "connected"
	ReconnectRequired Status = "reconnect_required"
)

type attempt struct {
	State                             [32]byte
	Session                           [32]byte
	Verifier, ClientID, SpreadsheetID string
	Expires                           time.Time
	Consumed                          bool
}
type grant struct{ RefreshToken, ClientID, SpreadsheetID string }

type Connection struct {
	cfg           Config
	store         *storage.Storage
	ctx           context.Context
	options       []option.ClientOption
	mu            sync.Mutex
	cachedGrant   string
	cachedService *sheets.Service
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
	if g.RefreshToken == "" || g.ClientID != c.cfg.OAuth.ClientID || g.SpreadsheetID != c.cfg.SpreadsheetID {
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
func (c *Connection) Origin() string {
	u, _ := url.Parse(c.cfg.OAuth.RedirectURL)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port != "" && !((u.Scheme == "https" && port == "443") || (u.Scheme == "http" && port == "80")) {
		host = net.JoinHostPort(strings.Trim(host, "[]"), port)
	}
	return strings.ToLower(u.Scheme) + "://" + host
}
func (c *Connection) Start(ctx context.Context, op Operator) (string, error) {
	state, verifier := oauth2.GenerateVerifier(), oauth2.GenerateVerifier()
	a := attempt{State: sha256.Sum256([]byte(state)), Session: op.SessionDigest, Verifier: verifier, ClientID: c.cfg.OAuth.ClientID, SpreadsheetID: c.cfg.SpreadsheetID, Expires: time.Now().Add(10 * time.Minute)}
	raw, err := c.seal(attemptKey, a)
	if err != nil {
		return "", err
	}
	err = c.store.EditSheetsOAuthRecords(ctx, op.Access, op.ExpiresAt, true, func(r storage.SheetsOAuthRecords) (storage.SheetsOAuthRecords, error) { r.Attempt = raw; return r, nil })
	if err != nil {
		return "", err
	}
	return c.cfg.OAuth.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.S256ChallengeOption(verifier), oauth2.SetAuthURLParam("prompt", "consent select_account")), nil
}

var errInvalidAttempt = errors.New("invalid attempt")

func (c *Connection) Complete(ctx context.Context, op Operator, state, code, providerError string) (Result, error) {
	var verifier, consumed string
	stateHash := sha256.Sum256([]byte(state))
	err := c.store.EditSheetsOAuthRecords(ctx, op.Access, op.ExpiresAt, true, func(r storage.SheetsOAuthRecords) (storage.SheetsOAuthRecords, error) {
		var a attempt
		if r.Attempt == "" || c.open(attemptKey, r.Attempt, &a) != nil || a.Consumed || !time.Now().Before(a.Expires) || a.ClientID != c.cfg.OAuth.ClientID || a.SpreadsheetID != c.cfg.SpreadsheetID || subtle.ConstantTimeCompare(a.State[:], stateHash[:]) != 1 || subtle.ConstantTimeCompare(a.Session[:], op.SessionDigest[:]) != 1 {
			return r, errInvalidAttempt
		}
		verifier = a.Verifier
		a.Verifier = ""
		a.Consumed = true
		var e error
		consumed, e = c.seal(attemptKey, a)
		if e != nil {
			return r, e
		}
		r.Attempt = consumed
		return r, nil
	})
	if errors.Is(err, errInvalidAttempt) {
		return InvalidAttempt, nil
	}
	if err != nil {
		return "", err
	}
	if providerError == "access_denied" {
		return Cancelled, nil
	}
	if providerError != "" || code == "" {
		return AuthorizationFailed, nil
	}
	token, err := c.cfg.OAuth.Exchange(c.ctx, code, oauth2.VerifierOption(verifier))
	if err != nil || token == nil || !token.Valid() || token.RefreshToken == "" {
		return AuthorizationFailed, nil
	}
	if scope := token.Extra("scope"); scope != nil && scope != sheets.SpreadsheetsReadonlyScope {
		return AuthorizationFailed, nil
	}
	client := &http.Client{Timeout: 15 * time.Second, Transport: &oauth2.Transport{Source: oauth2.StaticTokenSource(token), Base: http.DefaultTransport}}
	opts := append([]option.ClientOption{option.WithHTTPClient(client)}, c.options...)
	svc, err := sheets.NewService(c.ctx, opts...)
	if err != nil {
		return SheetUnavailable, nil
	}
	metadata, err := svc.Spreadsheets.Get(c.cfg.SpreadsheetID).Fields("spreadsheetId,sheets(properties(title))").Context(ctx).Do()
	if err != nil {
		return SheetUnavailable, nil
	}
	primary, po := c.cfg.SheetName, c.cfg.POSheetName
	if primary == "" {
		primary = "PESANAN"
	}
	if po == "" {
		po = "PERMINTAAN PEMBELIAN"
	}
	found := map[string]bool{}
	for _, s := range metadata.Sheets {
		if s != nil && s.Properties != nil {
			found[s.Properties.Title] = true
		}
	}
	if !found[primary] {
		return SheetUnavailable, nil
	}
	titles := []string{primary}
	if po != primary && found[po] {
		titles = append(titles, po)
	}
	ranges := make([]string, 0, len(titles))
	for _, title := range titles {
		ranges = append(ranges, "'"+strings.ReplaceAll(title, "'", "''")+"'!1:1")
	}
	headers, err := svc.Spreadsheets.Values.BatchGet(c.cfg.SpreadsheetID).Ranges(ranges...).Context(ctx).Do()
	if err != nil || len(headers.ValueRanges) != len(ranges) {
		return SheetUnavailable, nil
	}
	for _, r := range headers.ValueRanges {
		valid := false
		if r != nil && len(r.Values) > 0 {
			for _, v := range r.Values[0] {
				if v != nil && strings.TrimSpace(fmt.Sprint(v)) != "" {
					valid = true
					break
				}
			}
		}
		if !valid {
			return SheetUnavailable, nil
		}
	}
	encrypted, err := c.seal(grantKey, grant{RefreshToken: token.RefreshToken, ClientID: c.cfg.OAuth.ClientID, SpreadsheetID: c.cfg.SpreadsheetID})
	if err != nil {
		return "", err
	}
	err = c.store.EditSheetsOAuthRecords(ctx, op.Access, op.ExpiresAt, true, func(r storage.SheetsOAuthRecords) (storage.SheetsOAuthRecords, error) {
		if r.Attempt != consumed {
			return r, errInvalidAttempt
		}
		r.Grant = encrypted
		r.Attempt = ""
		return r, nil
	})
	if errors.Is(err, errInvalidAttempt) {
		return InvalidAttempt, nil
	}
	if err != nil {
		return "", err
	}
	return Connected, nil
}
func (c *Connection) Disconnect(ctx context.Context, op Operator) error {
	err := c.store.EditSheetsOAuthRecords(ctx, op.Access, op.ExpiresAt, false, func(r storage.SheetsOAuthRecords) (storage.SheetsOAuthRecords, error) {
		return storage.SheetsOAuthRecords{}, nil
	})
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.cachedGrant = ""
	c.cachedService = nil
	c.mu.Unlock()
	return nil
}
