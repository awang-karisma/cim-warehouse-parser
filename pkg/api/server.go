package api

import (
	"errors"
	"fmt"
	"github.com/awang-karisma/warehouse-parser/pkg/accurate"
	"github.com/awang-karisma/warehouse-parser/pkg/accurate/adapter"
	"github.com/awang-karisma/warehouse-parser/pkg/accurate/session"
	"github.com/awang-karisma/warehouse-parser/pkg/config"
	"github.com/awang-karisma/warehouse-parser/pkg/model"
	"github.com/awang-karisma/warehouse-parser/pkg/sheetsconnection"
	"github.com/awang-karisma/warehouse-parser/pkg/storage"
	"github.com/awang-karisma/warehouse-parser/pkg/telemetry"
	"github.com/awang-karisma/warehouse-parser/pkg/tilecache"
	"github.com/awang-karisma/warehouse-parser/pkg/version"
	"github.com/awang-karisma/warehouse-parser/pkg/worker"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humafiber"
	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/cors"
	"github.com/gofiber/fiber/v3/middleware/logger"
	"github.com/gofiber/fiber/v3/middleware/recover"
	"github.com/gofiber/fiber/v3/middleware/static"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime/debug"
	"strings"
	"time"
)

// Config holds dependencies for creating an API Server.
type Config struct {
	Store            *storage.Storage
	Worker           *worker.Worker
	AppConfig        *config.Config
	AccurateProvider accurate.Provider
	AccurateSession  *session.Manager
	AccurateRegistry *adapter.Registry
	SheetsConnection *sheetsconnection.Connection
	// SheetsFallback names where sync reads orders when SheetsConnection is nil (a SheetsFallback* value).
	SheetsFallback string
	TileCache      *tilecache.Cache
}

// Server wraps the Fiber v3 HTTP application and Huma v2 API.
type Server struct {
	app              *fiber.App
	humaAPI          huma.API
	store            *storage.Storage
	worker           *worker.Worker
	appConfig        *config.Config
	accurateProvider accurate.Provider
	accurateSession  *session.Manager
	accurateRegistry *adapter.Registry
	sheetsConnection *sheetsconnection.Connection
	sheetsFallback   string
	tileCache        *tilecache.Cache
	startTime        time.Time
	policyRoutes     map[string]struct{}
}

// New creates and initializes a new Fiber v3 API Server with middlewares and routes.
func New(cfg Config) *Server {
	app := fiber.New(fiber.Config{
		AppName:   "Warehouse Order Tracking API",
		BodyLimit: 10 * 1024 * 1024,
		ErrorHandler: func(c fiber.Ctx, err error) error {
			code := fiber.StatusInternalServerError
			var e *fiber.Error
			if errors.As(err, &e) {
				code = e.Code
			}
			return c.Status(code).JSON(fiber.Map{"error": err.Error()})
		},
	})
	tc := cfg.TileCache
	if tc == nil {
		appCfg := cfg.AppConfig
		if appCfg == nil {
			def := config.DefaultConfig()
			appCfg = &def
		}
		tc = tilecache.NewWithKeys(
			appCfg.MapTileCacheDir,
			appCfg.MapTileCacheTTL,
			appCfg.MapTileCacheMaxSizeMB*1024*1024,
			tilecache.ProviderKeys{
				Carto:     appCfg.MapCartoAPIKey,
				OSM:       appCfg.MapOSMAPIKey,
				Satellite: appCfg.MapEsriAPIKey,
			},
			nil,
		)
	}
	s := &Server{
		app:              app,
		store:            cfg.Store,
		worker:           cfg.Worker,
		appConfig:        cfg.AppConfig,
		startTime:        time.Now(),
		accurateProvider: cfg.AccurateProvider,
		accurateSession:  cfg.AccurateSession,
		accurateRegistry: cfg.AccurateRegistry,
		sheetsConnection: cfg.SheetsConnection,
		sheetsFallback:   cfg.SheetsFallback,
		tileCache:        tc,
		policyRoutes:     make(map[string]struct{}),
	}
	// Middlewares
	app.Use(s.telemetryMiddleware)
	app.Use(recover.New(recover.Config{
		EnableStackTrace: true,
		StackTraceHandler: func(c fiber.Ctx, e any) {
			stack := string(debug.Stack())
			fmt.Fprintf(os.Stderr, "recovered panic: %v\n\n%s\n", e, stack)
			if corr := telemetry.CorrelationFromContext(c.Context()); corr != nil {
				corr.PanicStack = stack
			}
		},
	}))
	app.Use(logger.New())
	app.Use(cors.New(cors.Config{
		ExposeHeaders: []string{telemetry.HeaderRequestID, telemetry.HeaderTraceID},
	}))

	humaCfg := huma.DefaultConfig("Warehouse Order Tracking API", version.Version)
	humaCfg.DocsRenderer = huma.DocsRendererScalar
	humaCfg.DocsPath = "/docs"
	humaCfg.OpenAPIPath = "/openapi"
	humaCfg.Components.Schemas = huma.NewMapRegistry("#/components/schemas/", func(t reflect.Type, hint string) string {
		name := huma.DefaultSchemaNamer(t, hint)
		elem := t
		for elem != nil && (elem.Kind() == reflect.Ptr || elem.Kind() == reflect.Slice || elem.Kind() == reflect.Array) {
			elem = elem.Elem()
		}
		if elem != nil && strings.Contains(elem.PkgPath(), "pkg/accurate") && !strings.HasPrefix(name, "Accurate") {
			return "Accurate" + name
		}
		return name
	})
	humaAPI := humafiber.New(app, humaCfg)
	s.humaAPI = humaAPI
	humaAPI.UseMiddleware(s.humaAuthMiddleware)

	s.registerOperations()
	// Raw Fiber routes
	s.registerRaw(http.MethodGet, "/api/v1/items/export", allOf(model.PermItemRead, model.PermItemExport), s.handleExportItems)
	s.registerRaw(http.MethodGet, "/api/v1/sync/events", allOf(model.PermSyncRead), s.handleSyncSSE)
	s.registerRaw(http.MethodGet, "/api/v1/customer-aliases/export", allOf(model.PermAliasRead, model.PermAliasExport), s.handleExportCustomerAliases)
	s.registerRaw(http.MethodPost, "/api/v1/customer-aliases/import", allOf(model.PermAliasImport), s.handleImportCustomerAliases)
	s.registerRaw(http.MethodGet, "/api/v1/map-tiles/config", anyOf(model.PermAreaRead, model.PermCustomerRead, model.PermAliasRead, model.PermAliasWrite), s.handleGetMapTileConfig)
	s.registerRaw(http.MethodGet, "/api/v1/map-tiles/:provider/:z/:x/:y", anyOf(model.PermAreaRead, model.PermCustomerRead, model.PermAliasRead, model.PermAliasWrite), s.handleGetMapTile)
	s.registerRaw(http.MethodGet, "/api/v1/sheets-connection", allOf(model.PermSheetsConnectionConfigure), s.handleSheetsStatus)
	s.registerRaw(http.MethodPost, "/api/v1/sheets-connection/start", allOf(model.PermSheetsConnectionConfigure, model.PermSyncTrigger), s.handleSheetsStart)
	s.registerRaw(http.MethodDelete, "/api/v1/sheets-connection", allOf(model.PermSheetsConnectionConfigure), s.handleSheetsDisconnect)
	s.registerRaw(http.MethodPost, "/api/v1/sheets-connection/spreadsheet/check", allOf(model.PermSheetsConnectionConfigure), s.handleSheetsSpreadsheetCheck)
	s.registerRaw(http.MethodPut, "/api/v1/sheets-connection/spreadsheet", allOf(model.PermSheetsConnectionConfigure, model.PermSyncTrigger), s.handleSheetsSpreadsheetSave)
	s.registerRaw(http.MethodGet, "/api/v1/sheets-connection/sheets", allOf(model.PermSheetsConnectionConfigure), s.handleSheetsTabs)
	s.registerRaw(http.MethodPut, "/api/v1/sheets-connection/sheets", allOf(model.PermSheetsConnectionConfigure, model.PermSyncTrigger), s.handleSheetsTabsSave)
	s.registerRaw(http.MethodGet, "/api/v1/sheets-connection/importer", allOf(model.PermSheetsConnectionConfigure, model.PermImporterRead), s.handleImporterMapping)
	s.registerRaw(http.MethodPut, "/api/v1/sheets-connection/importer", allOf(model.PermSheetsConnectionConfigure, model.PermImporterUpdate, model.PermSyncTrigger), s.handleImporterMappingSave)
	s.registerRaw(http.MethodPost, "/api/v1/sheets-connection/importer/preview", allOf(model.PermSheetsConnectionConfigure, model.PermImporterRead), s.handleImporterPreview)
	s.registerRaw(http.MethodPost, "/api/v1/sheets-connection/picker-session", allOf(model.PermSheetsConnectionConfigure, model.PermSyncTrigger), s.handleSheetsPickerSession)
	s.registerRaw(http.MethodPost, "/api/v1/sheets-connection/complete", allOf(model.PermSheetsConnectionConfigure, model.PermSyncTrigger), s.handleSheetsComplete)
	// Auth routes (raw Fiber routes)
	s.registerRaw(http.MethodGet, "/auth/config", publicPolicy, s.handleAuthConfig)
	s.registerRaw(http.MethodPost, "/auth/google/callback", publicPolicy, s.handleGoogleCallback)
	s.registerRaw(http.MethodGet, "/auth/me", publicPolicy, s.handleAuthMe)
	s.registerRaw(http.MethodPost, "/auth/logout", publicPolicy, s.handleLogout)

	// Admin routes (raw Fiber routes)
	s.registerRaw(http.MethodGet, "/api/v1/admin/users", allOf(model.PermUserRead), s.handleListUsers)
	s.registerRaw(http.MethodPut, "/api/v1/admin/users/:email/role", anyOf(model.PermUserCreate, model.PermUserUpdate), s.handleSetUserRole)
	s.registerRaw(http.MethodDelete, "/api/v1/admin/users/:email", allOf(model.PermUserDelete), s.handleDeleteUser)
	s.registerRaw(http.MethodPost, "/api/v1/admin/clear-database", allOf(model.PermDatabaseClear), s.handleClearDatabase)
	s.registerRaw(http.MethodPost, "/api/v1/admin/map-tiles/invalidate", allOf(model.PermSystemRead), s.handleInvalidateMapTileCache)
	s.registerRaw(http.MethodGet, "/api/v1/admin/permissions", allOf(model.PermRoleRead), s.handleListPermissions)
	s.registerRaw(http.MethodGet, "/api/v1/admin/roles", allOf(model.PermRoleRead), s.handleListRoles)
	s.registerRaw(http.MethodPost, "/api/v1/admin/roles", allOf(model.PermRoleCreate), s.handleCreateRole)
	s.registerRaw(http.MethodPut, "/api/v1/admin/roles/:id", allOf(model.PermRoleUpdate), s.handleUpdateRole)
	s.registerRaw(http.MethodDelete, "/api/v1/admin/roles/:id", allOf(model.PermRoleDelete), s.handleDeleteRole)
	s.verifyPolicyCoverage()
	s.policyRoutes = nil
	return s
}

// App returns the underlying Fiber app instance.
func (s *Server) App() *fiber.App {
	return s.app
}

// HumaAPI returns the underlying Huma API instance.
func (s *Server) HumaAPI() huma.API {
	return s.humaAPI
}

// SetupStaticFiles configures static asset serving and SPA fallback to index.html.
func (s *Server) SetupStaticFiles(distPath string) {
	s.app.Use("/assets", static.New(filepath.Join(distPath, "assets"), static.Config{
		ModifyResponse: func(c fiber.Ctx) error {
			c.Set("Cache-Control", "public, max-age=31536000, immutable")
			return nil
		},
	}))
	s.app.Get("/*", func(c fiber.Ctx) error {
		p := c.Path()
		if strings.HasPrefix(p, "/api") || strings.HasPrefix(p, "/health") || strings.HasPrefix(p, "/docs") || strings.HasPrefix(p, "/openapi") || strings.HasPrefix(p, "/auth") {
			return c.Next()
		}
		if strings.HasPrefix(p, "/assets/") || strings.HasPrefix(p, "/assets") {
			return c.Status(fiber.StatusNotFound).SendString("Asset not found")
		}
		targetFile := filepath.Join(distPath, filepath.Clean(p))
		if info, err := os.Stat(targetFile); err == nil && !info.IsDir() {
			if strings.HasSuffix(targetFile, ".html") {
				c.Set("Cache-Control", "no-cache, no-store, must-revalidate")
				c.Set("Pragma", "no-cache")
				c.Set("Expires", "0")
			}
			return c.SendFile(targetFile)
		}
		c.Set("Cache-Control", "no-cache, no-store, must-revalidate")
		c.Set("Pragma", "no-cache")
		c.Set("Expires", "0")
		return c.SendFile(filepath.Join(distPath, "index.html"))
	})
}

// SetupStaticFS configures static asset serving and SPA fallback using an in-memory or embedded fs.FS.
func (s *Server) SetupStaticFS(distFS fs.FS) {
	s.app.Use("/", static.New("", static.Config{
		FS:         distFS,
		IndexNames: []string{"index.html"},
		ModifyResponse: func(c fiber.Ctx) error {
			p := c.Path()
			if strings.HasPrefix(p, "/assets/") {
				c.Set("Cache-Control", "public, max-age=31536000, immutable")
			} else if p == "/" || strings.HasSuffix(p, ".html") {
				c.Set("Cache-Control", "no-cache, no-store, must-revalidate")
				c.Set("Pragma", "no-cache")
				c.Set("Expires", "0")
			}
			return nil
		},
	}))
	s.app.Get("/*", func(c fiber.Ctx) error {
		p := c.Path()
		if strings.HasPrefix(p, "/api") || strings.HasPrefix(p, "/health") || strings.HasPrefix(p, "/docs") || strings.HasPrefix(p, "/openapi") || strings.HasPrefix(p, "/auth") {
			return c.Next()
		}
		if strings.HasPrefix(p, "/assets/") || strings.HasPrefix(p, "/assets") {
			return c.Status(fiber.StatusNotFound).SendString("Asset not found")
		}
		indexData, err := fs.ReadFile(distFS, "index.html")
		if err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Frontend build not found")
		}
		c.Set("Content-Type", "text/html; charset=utf-8")
		c.Set("Cache-Control", "no-cache, no-store, must-revalidate")
		c.Set("Pragma", "no-cache")
		c.Set("Expires", "0")
		return c.Status(fiber.StatusOK).Send(indexData)
	})
}

func (s *Server) registerOperations() {
	registerOperation(s, publicPolicy, huma.Operation{
		OperationID: "health-check",
		Method:      http.MethodGet,
		Path:        "/health",
		Summary:     "Health check",
		Description: "Check the health and readiness of the API service",
		Tags:        []string{"system"},
	}, s.handleHealth)

	registerOperation(s, allOf(model.PermSyncRead), huma.Operation{
		OperationID: "get-worker-status",
		Method:      http.MethodGet,
		Path:        "/api/v1/status",
		Summary:     "Get worker status",
		Description: "Get background worker synchronization status and work hours info",
		Tags:        []string{"worker"},
	}, s.handleStatus)

	registerOperation(s, allOf(model.PermSyncTrigger), huma.Operation{
		OperationID: "trigger-sync",
		Method:      http.MethodPost,
		Path:        "/api/v1/sync",
		Summary:     "Trigger manual sync",
		Description: "Trigger an immediate synchronization from remote data source into local storage (force=true)",
		Tags:        []string{"worker"},
	}, s.handleSync)

	registerOperation(s, allOf(model.PermOrderRead), huma.Operation{
		OperationID: "list-orders",
		Method:      http.MethodGet,
		Path:        "/api/v1/orders",
		Summary:     "List orders",
		Description: "List orders with pagination and filters (customer, date, area, order_number, ecatalog_number)",
		Tags:        []string{"orders"},
	}, s.handleListOrders)

	registerOperation(s, allOf(model.PermOrderRead), huma.Operation{
		OperationID: "get-order-by-id",
		Method:      http.MethodGet,
		Path:        "/api/v1/orders/{id}",
		Summary:     "Get order by ID",
		Description: "Get a single order by its ID with all line items",
		Tags:        []string{"orders"},
	}, s.handleGetOrderByID)

	registerOperation(s, allOf(model.PermItemRead), huma.Operation{
		OperationID: "list-items",
		Method:      http.MethodGet,
		Path:        "/api/v1/items",
		Summary:     "List items",
		Description: "List normalized line items with pagination and filters (customer, nama_barang, status_order, date, order_number, ecatalog_number)",
		Tags:        []string{"items"},
	}, s.handleListItems)

	registerOperation(s, allOf(model.PermTimelineRead), huma.Operation{
		OperationID: "list-deliveries",
		Method:      http.MethodGet,
		Path:        "/api/v1/deliveries",
		Summary:     "List delivery shipments",
		Description: "Timeline shipment feed returning individual delivery shipments joined to source items",
		Tags:        []string{"deliveries"},
	}, s.handleListDeliveries)
	registerOperation(s, allOf(model.PermTimelineRead), huma.Operation{
		OperationID: "get-delivery-stats",
		Method:      http.MethodGet,
		Path:        "/api/v1/deliveries/stats",
		Summary:     "Get delivery stats",
		Description: "Get aggregated delivery KPI metrics (total, completed, pending, avg lead time)",
		Tags:        []string{"deliveries"},
	}, s.handleGetDeliveryStats)

	registerOperation(s, allOf(model.PermDashboardRead), huma.Operation{
		OperationID: "get-stats",
		Method:      http.MethodGet,
		Path:        "/api/v1/stats",
		Summary:     "Get stats",
		Description: "Get aggregated summary statistics of orders and items",
		Tags:        []string{"stats"},
	}, s.handleGetStats)
	registerOperation(s, allOf(model.PermDashboardRead), huma.Operation{
		OperationID: "get-dashboard-summary",
		Method:      http.MethodGet,
		Path:        "/api/v1/dashboard/summary",
		Summary:     "Get date-ranged dashboard summary",
		Description: "Aggregates dashboard orders, line items, and daily order volume by order placement date",
		Tags:        []string{"dashboard"},
	}, s.handleGetDashboardSummary)
	registerOperation(s, allOf(model.PermDashboardRead), huma.Operation{
		OperationID: "get-dashboard-status-trend",
		Method:      http.MethodGet,
		Path:        "/api/v1/dashboard/status-trend",
		Summary:     "Get historical order status trend",
		Description: "Returns the latest successful sync snapshot for each observed WITA calendar day",
		Tags:        []string{"dashboard"},
	}, s.handleGetDashboardStatusTrend)
	registerOperation(s, allOf(model.PermDashboardRead), huma.Operation{
		OperationID: "get-dashboard-status-changes",
		Method:      http.MethodGet,
		Path:        "/api/v1/dashboard/status-changes",
		Summary:     "Get daily order status changes",
		Description: "Counts orders first observed or ending in a different status on each successful WITA observation day",
		Tags:        []string{"dashboard"},
	}, s.handleGetDashboardStatusChanges)
	registerOperation(s, allOf(model.PermDashboardRead), huma.Operation{
		OperationID: "get-dashboard-operations",
		Method:      http.MethodGet,
		Path:        "/api/v1/dashboard/operations",
		Summary:     "Get operational warehouse metrics",
		Description: "Returns active backlog orders, shelf-ready items, and active delivery runs",
		Tags:        []string{"dashboard"},
	}, s.handleGetDashboardOperations)
	registerOperation(s, allOf(model.PermDashboardRead), huma.Operation{
		OperationID: "get-dashboard-pressure",
		Method:      http.MethodGet,
		Path:        "/api/v1/dashboard/pressure",
		Summary:     "Get order-date-filtered pressure metrics",
		Description: "Returns ranked areas and customers with unfinished items and average policy-calculated lead time",
		Tags:        []string{"dashboard"},
	}, s.handleGetDashboardPressure)
	registerOperation(s, allOf(model.PermSyncRead), huma.Operation{
		OperationID: "list-sync-history",
		Method:      http.MethodGet,
		Path:        "/api/v1/sync/history",
		Summary:     "List sync history",
		Description: "List historical background worker sync records with pagination",
		Tags:        []string{"worker"},
	}, s.handleListSyncHistory)

	registerOperation(s, allOf(model.PermCustomerRead), huma.Operation{
		OperationID: "list-customers",
		Method:      http.MethodGet,
		Path:        "/api/v1/customers",
		Summary:     "List customers",
		Description: "List aggregated customer summaries with status breakdowns and pagination",
		Tags:        []string{"customers"},
	}, s.handleListCustomers)
	registerOperation(s, allOf(model.PermCustomerRead), huma.Operation{
		OperationID: "get-customer-by-name",
		Method:      http.MethodGet,
		Path:        "/api/v1/customers/{name}",
		Summary:     "Get customer detail",
		Description: "Get aggregated customer summary, coordinates, and delivery contact details by customer name",
		Tags:        []string{"customers"},
	}, s.handleGetCustomerByName)

	registerOperation(s, allOf(model.PermAreaRead), huma.Operation{
		OperationID: "list-areas",
		Method:      http.MethodGet,
		Path:        "/api/v1/areas",
		Summary:     "List areas",
		Description: "List regional area summaries with order and status breakdowns",
		Tags:        []string{"areas"},
	}, s.handleListAreas)

	registerOperation(s, anyOf(model.PermOrderRead, model.PermItemRead, model.PermCustomerRead), huma.Operation{
		OperationID: "search",
		Method:      http.MethodGet,
		Path:        "/api/v1/search",
		Summary:     "Global search",
		Description: "Search across orders, line items, and customers",
		Tags:        []string{"search"},
	}, s.handleSearch)

	registerOperation(s, allOf(model.PermSystemRead), huma.Operation{
		OperationID: "get-config",
		Method:      http.MethodGet,
		Path:        "/api/v1/config",
		Summary:     "Get system configuration",
		Description: "Get worker scheduling, timezone, and spreadsheet configuration parameters",
		Tags:        []string{"system"},
	}, s.handleConfig)

	registerOperation(s, allOf(model.PermSystemRead), huma.Operation{
		OperationID: "get-system-info",
		Method:      http.MethodGet,
		Path:        "/api/v1/system",
		Summary:     "Get system diagnostics",
		Description: "Get runtime stats, uptime, port, db path, and SQLite table metrics",
		Tags:        []string{"system"},
	}, s.handleSystem)

	registerOperation(s, allOf(model.PermAliasRead), huma.Operation{
		OperationID: "get-customer-aliases",
		Method:      http.MethodGet,
		Path:        "/api/v1/customer-aliases",
		Summary:     "Get customer aliases",
		Description: "Get customer name aliases grouped by canonical customer name",
		Tags:        []string{"customers"},
	}, s.handleGetCustomerAliases)

	registerOperation(s, allOf(model.PermAliasWrite), huma.Operation{
		OperationID: "set-customer-alias",
		Method:      http.MethodPut,
		Path:        "/api/v1/customer-aliases",
		Summary:     "Set customer alias",
		Description: "Create or update a customer name alias mapping",
		Tags:        []string{"customers"},
	}, s.handleSetCustomerAlias)

	registerOperation(s, allOf(model.PermAliasDelete), huma.Operation{
		OperationID: "delete-customer-alias",
		Method:      http.MethodDelete,
		Path:        "/api/v1/customer-aliases/{alias}",
		Summary:     "Delete customer alias",
		Description: "Delete a customer name alias mapping",
		Tags:        []string{"customers"},
	}, s.handleDeleteCustomerAlias)

	registerOperation(s, allOf(model.PermAliasWrite), huma.Operation{
		OperationID: "set-customer-location",
		Method:      http.MethodPut,
		Path:        "/api/v1/customers/location",
		Summary:     "Set or clear customer coordinates",
		Description: "Set or clear WGS84 latitude and longitude coordinates for a customer",
		Tags:        []string{"customers"},
	}, s.handleSetCustomerLocation)
	registerOperation(s, anyOf(model.PermShippingPrint, model.PermSystemRead), huma.Operation{
		OperationID: "get-sender-info",
		Method:      http.MethodGet,
		Path:        "/api/v1/sender-info",
		Summary:     "Get sender info",
		Description: "Get company sender identity and address printed on shipping labels",
		Tags:        []string{"config"},
	}, s.handleGetSenderInfo)
	registerOperation(s, allOf(model.PermSystemRead), huma.Operation{
		OperationID: "set-sender-info",
		Method:      http.MethodPut,
		Path:        "/api/v1/sender-info",
		Summary:     "Update sender info",
		Description: "Update company sender identity and address printed on shipping labels",
		Tags:        []string{"config"},
	}, s.handleSetSenderInfo)

	registerOperation(s, allOf(model.PermWorkdayRead), huma.Operation{
		OperationID: "get-workday-policies",
		Method:      http.MethodGet,
		Path:        "/api/v1/workday-policies",
		Summary:     "Get workday policies",
		Description: "Get chronological history of effective workday schedules for lead-time calculation",
		Tags:        []string{"config"},
	}, s.handleGetWorkdayPolicies)

	registerOperation(s, allOf(model.PermWorkdayUpdate), huma.Operation{
		OperationID: "set-workday-policy",
		Method:      http.MethodPut,
		Path:        "/api/v1/workday-policies",
		Summary:     "Set workday policy",
		Description: "Set or replace active workdays effective from current local date and recalculate lead times",
		Tags:        []string{"config"},
	}, s.handleSetWorkdayPolicy)

	registerOperation(s, selfServicePolicy, huma.Operation{
		OperationID: "set-user-locale",
		Method:      http.MethodPut,
		Path:        "/api/v1/user/locale",
		Summary:     "Update user locale",
		Description: "Persist the current user's preferred language locale ('en' or 'id')",
		Tags:        []string{"user"},
	}, s.handleSetUserLocale)

	// Custom Page Designs Endpoints
	registerOperation(s, allOf(model.PermDesignRead), huma.Operation{
		OperationID: "get-page-designs",
		Method:      http.MethodGet,
		Path:        "/api/v1/page-designs",
		Summary:     "List page designs",
		Description: "Get all custom page designs for barcode label printing",
		Tags:        []string{"barcode"},
	}, s.handleGetPageDesigns)

	registerOperation(s, allOf(model.PermDesignCreate), huma.Operation{
		OperationID: "create-page-design",
		Method:      http.MethodPost,
		Path:        "/api/v1/page-designs",
		Summary:     "Create page design",
		Description: "Create a new custom page design for barcode label printing",
		Tags:        []string{"barcode"},
	}, s.handleCreatePageDesign)

	registerOperation(s, allOf(model.PermDesignUpdate), huma.Operation{
		OperationID: "update-page-design",
		Method:      http.MethodPut,
		Path:        "/api/v1/page-designs/{id}",
		Summary:     "Update page design",
		Description: "Update an existing custom page design",
		Tags:        []string{"barcode"},
	}, s.handleUpdatePageDesign)

	registerOperation(s, allOf(model.PermDesignDelete), huma.Operation{
		OperationID: "delete-page-design",
		Method:      http.MethodDelete,
		Path:        "/api/v1/page-designs/{id}",
		Summary:     "Delete page design",
		Description: "Delete a custom page design",
		Tags:        []string{"barcode"},
	}, s.handleDeletePageDesign)
	registerOperation(s, allOf(model.PermPresetRead), huma.Operation{
		OperationID: "get-label-layout-presets",
		Method:      http.MethodGet,
		Path:        "/api/v1/label-layout-presets",
		Summary:     "List label layout presets",
		Description: "List reusable barcode label element arrangements",
		Tags:        []string{"barcode"},
	}, s.handleGetLabelLayoutPresets)

	registerOperation(s, allOf(model.PermPresetCreate), huma.Operation{
		OperationID: "create-label-layout-preset",
		Method:      http.MethodPost,
		Path:        "/api/v1/label-layout-presets",
		Summary:     "Create label layout preset",
		Tags:        []string{"barcode"},
	}, s.handleCreateLabelLayoutPreset)

	registerOperation(s, allOf(model.PermPresetUpdate), huma.Operation{
		OperationID: "update-label-layout-preset",
		Method:      http.MethodPut,
		Path:        "/api/v1/label-layout-presets/{id}",
		Summary:     "Update label layout preset",
		Tags:        []string{"barcode"},
	}, s.handleUpdateLabelLayoutPreset)

	registerOperation(s, allOf(model.PermPresetDelete), huma.Operation{
		OperationID: "delete-label-layout-preset",
		Method:      http.MethodDelete,
		Path:        "/api/v1/label-layout-presets/{id}",
		Summary:     "Delete label layout preset",
		Tags:        []string{"barcode"},
	}, s.handleDeleteLabelLayoutPreset)

	// Delivery Flow Endpoints
	registerOperation(s, allOf(model.PermDeliveryRead), huma.Operation{
		OperationID: "get-delivery-candidates",
		Method:      http.MethodGet,
		Path:        "/api/v1/delivery-flow/candidates",
		Summary:     "List delivery candidates",
		Description: "Get candidate orders containing unfinished items for delivery planning",
		Tags:        []string{"delivery-flow"},
	}, s.handleGetDeliveryCandidates)

	registerOperation(s, allOf(model.PermDriverRead), huma.Operation{
		OperationID: "list-delivery-drivers",
		Method:      http.MethodGet,
		Path:        "/api/v1/delivery-drivers",
		Summary:     "List delivery drivers",
		Description: "Get all delivery drivers",
		Tags:        []string{"delivery-flow"},
	}, s.handleGetDeliveryDrivers)

	registerOperation(s, allOf(model.PermDriverCreate), huma.Operation{
		OperationID: "create-delivery-driver",
		Method:      http.MethodPost,
		Path:        "/api/v1/delivery-drivers",
		Summary:     "Create delivery driver",
		Description: "Create a new delivery driver",
		Tags:        []string{"delivery-flow"},
	}, s.handleCreateDeliveryDriver)

	registerOperation(s, allOf(model.PermDriverUpdate), huma.Operation{
		OperationID: "update-delivery-driver",
		Method:      http.MethodPut,
		Path:        "/api/v1/delivery-drivers/{id}",
		Summary:     "Update delivery driver",
		Description: "Update an existing delivery driver",
		Tags:        []string{"delivery-flow"},
	}, s.handleUpdateDeliveryDriver)

	registerOperation(s, allOf(model.PermDriverDelete), huma.Operation{
		OperationID: "delete-delivery-driver",
		Method:      http.MethodDelete,
		Path:        "/api/v1/delivery-drivers/{id}",
		Summary:     "Delete delivery driver",
		Description: "Delete a delivery driver",
		Tags:        []string{"delivery-flow"},
	}, s.handleDeleteDeliveryDriver)

	registerOperation(s, allOf(model.PermDeliveryRead), huma.Operation{
		OperationID: "list-delivery-runs",
		Method:      http.MethodGet,
		Path:        "/api/v1/delivery-runs",
		Summary:     "List delivery runs",
		Description: "Get planned delivery runs matching optional filters",
		Tags:        []string{"delivery-flow"},
	}, s.handleGetDeliveryRuns)

	registerOperation(s, allOf(model.PermDeliveryRead), huma.Operation{
		OperationID: "get-delivery-run",
		Method:      http.MethodGet,
		Path:        "/api/v1/delivery-runs/{id}",
		Summary:     "Get delivery run",
		Description: "Get details and items of a specific delivery run",
		Tags:        []string{"delivery-flow"},
	}, s.handleGetDeliveryRunByID)

	registerOperation(s, allOf(model.PermDeliveryCreate), huma.Operation{
		OperationID: "create-delivery-run",
		Method:      http.MethodPost,
		Path:        "/api/v1/delivery-runs",
		Summary:     "Create delivery run",
		Description: "Create a new delivery run with items",
		Tags:        []string{"delivery-flow"},
	}, s.handleCreateDeliveryRun)

	registerOperation(s, allOf(model.PermDeliveryUpdate), huma.Operation{
		OperationID: "update-delivery-run",
		Method:      http.MethodPut,
		Path:        "/api/v1/delivery-runs/{id}",
		Summary:     "Update delivery run",
		Description: "Update an existing delivery run and its items",
		Tags:        []string{"delivery-flow"},
	}, s.handleUpdateDeliveryRun)

	registerOperation(s, allOf(model.PermDeliveryUpdate), huma.Operation{
		OperationID: "update-delivery-run-status",
		Method:      http.MethodPatch,
		Path:        "/api/v1/delivery-runs/{id}/status",
		Summary:     "Update delivery run status",
		Description: "Update the status of an existing delivery run",
		Tags:        []string{"delivery-flow"},
	}, s.handleUpdateDeliveryRunStatus)

	registerOperation(s, allOf(model.PermDeliveryUpdate), huma.Operation{
		OperationID: "update-delivery-run-driver",
		Method:      http.MethodPatch,
		Path:        "/api/v1/delivery-runs/{id}/driver",
		Summary:     "Update delivery run driver",
		Description: "Update the assigned driver for an existing delivery run",
		Tags:        []string{"delivery-flow"},
	}, s.handleUpdateDeliveryRunDriver)
	registerOperation(s, allOf(model.PermDeliveryPick), huma.Operation{
		OperationID: "toggle-delivery-run-item-pick",
		Method:      http.MethodPatch,
		Path:        "/api/v1/delivery-runs/{id}/items/{item_id}/pick",
		Summary:     "Toggle delivery run item pick",
		Description: "Toggle the picked status of an item within a delivery run",
		Tags:        []string{"delivery-flow"},
	}, s.handleToggleDeliveryRunItemPick)

	registerOperation(s, allOf(model.PermDeliveryDelete), huma.Operation{
		OperationID: "delete-delivery-run",
		Method:      http.MethodDelete,
		Path:        "/api/v1/delivery-runs/{id}",
		Summary:     "Delete delivery run",
		Description: "Delete a delivery run and its items",
		Tags:        []string{"delivery-flow"},
	}, s.handleDeleteDeliveryRun)

	// Accurate Online Integration Endpoints
	registerOperation(s, allOf(model.PermAccurateRead), huma.Operation{
		OperationID: "get-accurate-status",
		Method:      http.MethodGet,
		Path:        "/api/v1/accurate/status",
		Summary:     "Get Accurate Online integration status",
		Tags:        []string{"accurate"},
	}, s.handleAccurateStatus)

	registerOperation(s, allOf(model.PermAccurateCreate), huma.Operation{
		OperationID: "accurate-login",
		Method:      http.MethodPost,
		Path:        "/api/v1/accurate/login",
		Summary:     "Login or submit MFA for Accurate Online",
		Tags:        []string{"accurate"},
	}, s.handleAccurateLogin)

	registerOperation(s, allOf(model.PermAccurateDelete), huma.Operation{
		OperationID: "accurate-logout",
		Method:      http.MethodPost,
		Path:        "/api/v1/accurate/logout",
		Summary:     "Log out from Accurate Online session",
		Tags:        []string{"accurate"},
	}, s.handleAccurateLogout)

	registerOperation(s, allOf(model.PermAccurateRead), huma.Operation{
		OperationID: "get-accurate-databases",
		Method:      http.MethodGet,
		Path:        "/api/v1/accurate/databases",
		Summary:     "List accessible Accurate databases",
		Tags:        []string{"accurate"},
	}, s.handleAccurateDatabases)

	registerOperation(s, allOf(model.PermAccurateUpdate), huma.Operation{
		OperationID: "select-accurate-database",
		Method:      http.MethodPost,
		Path:        "/api/v1/accurate/database",
		Summary:     "Select and open Accurate database",
		Tags:        []string{"accurate"},
	}, s.handleAccurateSelectDatabase)

	registerOperation(s, allOf(model.PermAccurateRead), huma.Operation{
		OperationID: "search-accurate-items",
		Method:      http.MethodGet,
		Path:        "/api/v1/accurate/items",
		Summary:     "Search items from Accurate inventory",
		Tags:        []string{"accurate"},
	}, s.handleAccurateItems)

	registerOperation(s, allOf(model.PermAccurateRead), huma.Operation{
		OperationID: "get-accurate-sources",
		Method:      http.MethodGet,
		Path:        "/api/v1/accurate/sources",
		Summary:     "List registered Accurate transaction sources",
		Tags:        []string{"accurate"},
	}, s.handleAccurateSources)

	registerOperation(s, allOf(model.PermAccurateRead), huma.Operation{
		OperationID: "get-accurate-source-documents",
		Method:      http.MethodGet,
		Path:        "/api/v1/accurate/sources/{source}/documents",
		Summary:     "List documents for an Accurate transaction source",
		Tags:        []string{"accurate"},
	}, s.handleAccurateSourceDocuments)

	registerOperation(s, allOf(model.PermAccurateRead), huma.Operation{
		OperationID: "get-accurate-source-document-items",
		Method:      http.MethodGet,
		Path:        "/api/v1/accurate/sources/{source}/documents/{id}/items",
		Summary:     "Get line items for an Accurate source document",
		Tags:        []string{"accurate"},
	}, s.handleAccurateSourceDocumentItems)

	// Elitech Data Logger endpoints
	registerOperation(s, allOf(model.PermLoggerSessionRead), huma.Operation{
		OperationID: "list-datalogger-sessions",
		Method:      http.MethodGet,
		Path:        "/api/v1/datalogger/sessions",
		Summary:     "List datalogger sessions",
		Description: "List stored Elitech temperature/humidity data logger sessions",
		Tags:        []string{"datalogger"},
	}, s.handleGetDataloggerSessions)

	registerOperation(s, allOf(model.PermLoggerSessionRead), huma.Operation{
		OperationID: "get-datalogger-session",
		Method:      http.MethodGet,
		Path:        "/api/v1/datalogger/sessions/{id}",
		Summary:     "Get datalogger session",
		Description: "Get metadata for a single datalogger session",
		Tags:        []string{"datalogger"},
	}, s.handleGetDataloggerSession)

	registerOperation(s, allOf(model.PermLoggerSessionRead), huma.Operation{
		OperationID: "get-datalogger-records",
		Method:      http.MethodGet,
		Path:        "/api/v1/datalogger/sessions/{id}/records",
		Summary:     "Get datalogger session records",
		Description: "Get timestamped readings for a single datalogger session",
		Tags:        []string{"datalogger"},
	}, s.handleGetDataloggerRecords)

	registerOperation(s, allOf(model.PermLoggerSessionRead), huma.Operation{
		OperationID: "get-datalogger-records-batch",
		Method:      http.MethodPost,
		Path:        "/api/v1/datalogger/records/batch",
		Summary:     "Batch fetch datalogger records",
		Description: "Fetch timestamped readings grouped by session ID for multi-session comparison",
		Tags:        []string{"datalogger"},
	}, s.handleGetDataloggerRecordsBatch)

	registerOperation(s, allOf(model.PermLoggerSessionCreate), huma.Operation{
		OperationID: "create-datalogger-session",
		Method:      http.MethodPost,
		Path:        "/api/v1/datalogger/sessions",
		Summary:     "Create datalogger session",
		Description: "Save a new datalogger session and its readings",
		Tags:        []string{"datalogger"},
	}, s.handleCreateDataloggerSession)

	registerOperation(s, allOf(model.PermLoggerSessionDelete), huma.Operation{
		OperationID: "delete-datalogger-session",
		Method:      http.MethodDelete,
		Path:        "/api/v1/datalogger/sessions/{id}",
		Summary:     "Delete datalogger session",
		Description: "Delete a datalogger session and its associated readings",
		Tags:        []string{"datalogger"},
	}, s.handleDeleteDataloggerSession)

	registerOperation(s, allOf(model.PermLoggerSessionUpdate), huma.Operation{
		OperationID: "rename-datalogger-session",
		Method:      http.MethodPut,
		Path:        "/api/v1/datalogger/sessions/{id}/name",
		Summary:     "Rename datalogger session",
		Description: "Rename an existing datalogger session",
		Tags:        []string{"datalogger"},
	}, s.handleRenameDataloggerSession)

	registerOperation(s, allOf(model.PermLoggerProfileRead), huma.Operation{
		OperationID: "list-datalogger-profiles",
		Method:      http.MethodGet,
		Path:        "/api/v1/datalogger/profiles",
		Summary:     "List datalogger configuration profiles",
		Description: "List saved reusable Elitech data logger configuration profiles",
		Tags:        []string{"datalogger"},
	}, s.handleGetDataloggerProfiles)

	registerOperation(s, allOf(model.PermLoggerProfileCreate), huma.Operation{
		OperationID: "create-datalogger-profile",
		Method:      http.MethodPost,
		Path:        "/api/v1/datalogger/profiles",
		Summary:     "Create datalogger configuration profile",
		Description: "Create a reusable Elitech data logger configuration profile",
		Tags:        []string{"datalogger"},
	}, s.handleCreateDataloggerProfile)

	registerOperation(s, allOf(model.PermLoggerProfileUpdate), huma.Operation{
		OperationID: "update-datalogger-profile",
		Method:      http.MethodPut,
		Path:        "/api/v1/datalogger/profiles/{id}",
		Summary:     "Update datalogger configuration profile",
		Description: "Update an existing Elitech data logger configuration profile",
		Tags:        []string{"datalogger"},
	}, s.handleUpdateDataloggerProfile)

	registerOperation(s, allOf(model.PermLoggerProfileDelete), huma.Operation{
		OperationID: "delete-datalogger-profile",
		Method:      http.MethodDelete,
		Path:        "/api/v1/datalogger/profiles/{id}",
		Summary:     "Delete datalogger configuration profile",
		Description: "Delete an existing Elitech data logger configuration profile",
		Tags:        []string{"datalogger"},
	}, s.handleDeleteDataloggerProfile)

	registerOperation(s, allOf(model.PermPurchaseOrderRead), huma.Operation{
		OperationID: "list-purchase-orders",
		Method:      http.MethodGet,
		Path:        "/api/v1/purchase-orders",
		Summary:     "List purchase order items",
		Description: "List normalized items from the PERMINTAAN PEMBELIAN sheet with filtering, sorting, pagination, and stats",
		Tags:        []string{"purchase-orders"},
	}, s.handleListPurchaseOrders)
}

// clearSessionCookie expires the warehouse_session cookie.
func clearSessionCookie(c fiber.Ctx) {
	c.Cookie(&fiber.Cookie{
		Name:     "warehouse_session",
		Value:    "",
		Path:     "/",
		HTTPOnly: true,
		Secure:   c.Protocol() == "https",
		SameSite: "Lax",
		MaxAge:   -1,
		Expires:  time.Now().Add(-1 * time.Hour),
	})
}
