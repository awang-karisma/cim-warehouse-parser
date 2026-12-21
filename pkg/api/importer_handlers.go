package api

import (
	"encoding/json"
	"github.com/awang-karisma/warehouse-parser/pkg/sheetsconnection"
	"github.com/gofiber/fiber/v3"
)

func (s *Server) handleImporterMapping(c fiber.Ctx) error {
	if s.sheetsConnection == nil {
		return fiber.ErrNotFound
	}
	mapping, err := s.sheetsConnection.ImportMapping(c.Context())
	if err != nil {
		return sheetsError(err)
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(mapping)
}

func (s *Server) handleImporterMappingSave(c fiber.Ctx) error {
	if s.sheetsConnection == nil {
		return fiber.ErrNotFound
	}
	if !sheetsSameOrigin(c) {
		return fiber.ErrForbidden
	}
	var mapping sheetsconnection.ImportMapping
	if err := json.Unmarshal(c.Body(), &mapping); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid importer mapping")
	}
	if err := s.sheetsConnection.SaveImportMapping(c.Context(), sheetsOperator(c), mapping); err != nil {
		return sheetsError(err)
	}
	s.worker.RequestImmediateSync()
	return c.JSON(mapping)
}

func (s *Server) handleImporterPreview(c fiber.Ctx) error {
	if s.sheetsConnection == nil {
		return fiber.ErrNotFound
	}
	var mapping sheetsconnection.ImportMapping
	if err := json.Unmarshal(c.Body(), &mapping); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid importer mapping")
	}
	preview, err := s.sheetsConnection.PreviewImport(c.Context(), mapping)
	if err != nil {
		return sheetsError(err)
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(preview)
}
