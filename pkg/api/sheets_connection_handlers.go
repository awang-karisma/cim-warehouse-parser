package api

import (
	"crypto/sha256"
	"errors"
	"net/url"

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
func sheetsOperator(c fiber.Ctx) sheetsconnection.Operator {
	a := accessFromContext(c.Context())
	return sheetsconnection.Operator{Access: a.identity, ExpiresAt: a.expiresAt, SessionDigest: sha256.Sum256([]byte(c.Cookies("warehouse_session")))}
}
func (s *Server) handleSheetsStatus(c fiber.Ctx) error {
	if s.sheetsConnection == nil {
		return c.JSON(fiber.Map{"state": "disabled"})
	}
	state, err := s.sheetsConnection.Status(c.Context())
	if err != nil {
		return sheetsError(err)
	}
	return c.JSON(fiber.Map{"state": state})
}
func (s *Server) handleSheetsStart(c fiber.Ctx) error {
	if s.sheetsConnection == nil {
		return fiber.ErrNotFound
	}
	if s.worker == nil {
		return sheetsError(nil)
	}
	if c.Get("Origin") != s.sheetsConnection.Origin() {
		return fiber.ErrForbidden
	}
	address, err := s.sheetsConnection.Start(c.Context(), sheetsOperator(c))
	if err != nil {
		return sheetsError(err)
	}
	return c.JSON(fiber.Map{"authorization_url": address})
}
func (s *Server) handleSheetsDisconnect(c fiber.Ctx) error {
	if s.sheetsConnection == nil {
		return fiber.ErrNotFound
	}
	if c.Get("Origin") != s.sheetsConnection.Origin() {
		return fiber.ErrForbidden
	}
	if err := s.sheetsConnection.Disconnect(c.Context(), sheetsOperator(c)); err != nil {
		return sheetsError(err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}
func (s *Server) handleSheetsCallback(c fiber.Ctx) error {
	if c.Method() != fiber.MethodGet {
		return fiber.ErrMethodNotAllowed
	}
	if s.sheetsConnection == nil {
		return fiber.ErrNotFound
	}
	if s.worker == nil {
		return sheetsError(nil)
	}
	q, err := url.ParseQuery(string(c.Request().URI().QueryString()))
	result := sheetsconnection.InvalidAttempt
	if err == nil && len(q["state"]) == 1 && q.Get("state") != "" && ((len(q["code"]) == 1 && q.Get("code") != "" && len(q["error"]) == 0) || (len(q["error"]) == 1 && q.Get("error") != "" && len(q["code"]) == 0)) {
		result, err = s.sheetsConnection.Complete(c.Context(), sheetsOperator(c), q.Get("state"), q.Get("code"), q.Get("error"))
		if err != nil {
			return sheetsError(err)
		}
		if result == sheetsconnection.Connected {
			s.worker.RequestImmediateSync()
		}
	}
	c.Set("Location", "/settings?sheets_connection="+string(result))
	return c.SendStatus(fiber.StatusSeeOther)
}
