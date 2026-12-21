package api

import (
	"bufio"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/awang-karisma/warehouse-parser/pkg/config"
	"github.com/awang-karisma/warehouse-parser/pkg/model"
	"github.com/awang-karisma/warehouse-parser/pkg/storage"
	"github.com/awang-karisma/warehouse-parser/pkg/version"
	"github.com/awang-karisma/warehouse-parser/pkg/worker"
	"github.com/danielgtaylor/huma/v2"
	"github.com/gofiber/fiber/v3"
)

type ResultStatus string

const ResultOK ResultStatus = "ok"

// HealthResponse defines the health check response.
type HealthResponse struct {
	Status string `json:"status" example:"ok"`
}

// StatusResponse defines the worker status payload.
type StatusResponse struct {
	Status            string              `json:"status" example:"IDLE"`
	IsInsideWorkHours bool                `json:"is_inside_work_hours"`
	LastSync          *time.Time          `json:"last_sync,omitempty"`
	NextSync          *time.Time          `json:"next_sync,omitempty"`
	LastDurationMs    int64               `json:"last_duration_ms,omitempty"`
	Error             string              `json:"error,omitempty"`
	LastRecord        *storage.SyncRecord `json:"last_record,omitempty"`
}

// SyncResponse defines the response after triggering a manual sync.
type SyncResponse struct {
	Status  string              `json:"status" example:"ok"`
	Message string              `json:"message" example:"sync completed successfully"`
	Record  *storage.SyncRecord `json:"record,omitempty"`
}

// OrdersResponse defines the paginated response for orders.
type OrdersResponse struct {
	Total  int           `json:"total"`
	Limit  int           `json:"limit"`
	Offset int           `json:"offset"`
	Orders []model.Order `json:"orders"`
}

// ItemsResponse defines the paginated response for normalized items.
type ItemsResponse struct {
	Total  int                    `json:"total"`
	Limit  int                    `json:"limit"`
	Offset int                    `json:"offset"`
	Items  []model.NormalizedItem `json:"items"`
}

// Outputs wrapping payloads in Body
type HealthOutput struct {
	Body HealthResponse
}

type StatusOutput struct {
	Body StatusResponse
}

type SyncOutput struct {
	Body SyncResponse
}

type OrdersOutput struct {
	Body OrdersResponse
}

type OrderDetailOutput struct {
	Body model.Order
}

type ItemsOutput struct {
	Body ItemsResponse
}

type StatsOutput struct {
	Body storage.Stats
}

type DashboardSummaryInput struct {
	From string `query:"from" doc:"Inclusive order placement start date (YYYY-MM-DD)"`
	To   string `query:"to" doc:"Inclusive order placement end date (YYYY-MM-DD)"`
}

type DashboardTrendInput struct {
	From string `query:"from" doc:"Inclusive WITA observation start date (YYYY-MM-DD)"`
	To   string `query:"to" doc:"Inclusive WITA observation end date (YYYY-MM-DD)"`
}

type DashboardSummaryOutput struct {
	Body storage.DashboardSummary
}

type DashboardTrendResponse struct {
	Points []storage.OrderStatusPoint `json:"points"`
}

type DashboardTrendOutput struct {
	Body DashboardTrendResponse
}

type DashboardStatusChangesOutput struct {
	Body struct {
		Points []storage.OrderStatusChangePoint `json:"points"`
	}
}

type DashboardOperationsOutput struct {
	Body storage.DashboardOperations
}

type DashboardPressureInput struct {
	From string `query:"from" doc:"Inclusive order placement start date (YYYY-MM-DD)"`
	To   string `query:"to" doc:"Inclusive order placement end date (YYYY-MM-DD)"`
}

type DashboardPressureOutput struct {
	Body storage.DashboardPressure
}

// Sync history
type ListSyncHistoryInput struct {
	Limit  int `query:"limit" default:"10" doc:"Max records"`
	Offset int `query:"offset" default:"0" doc:"Pagination offset"`
}

type SyncHistoryResponse struct {
	Total   int                  `json:"total"`
	Limit   int                  `json:"limit"`
	Offset  int                  `json:"offset"`
	Records []storage.SyncRecord `json:"records"`
}

type SyncHistoryOutput struct {
	Body SyncHistoryResponse
}

// Customers
type ListCustomersInput struct {
	Search string `query:"search" doc:"Search customer name"`
	Area   string `query:"area" doc:"Filter by area"`
	Limit  int    `query:"limit" default:"20" doc:"Max customers"`
	Offset int    `query:"offset" default:"0" doc:"Pagination offset"`
}

type CustomersResponse struct {
	Total     int                       `json:"total"`
	Limit     int                       `json:"limit"`
	Offset    int                       `json:"offset"`
	Customers []storage.CustomerSummary `json:"customers"`
}

type CustomersOutput struct {
	Body CustomersResponse
}

// Areas
type AreasResponse struct {
	Total int                   `json:"total"`
	Areas []storage.AreaSummary `json:"areas"`
}

type AreasOutput struct {
	Body AreasResponse
}

// Search
type SearchInput struct {
	Q     string `query:"q" required:"true" doc:"Search query"`
	Type  string `query:"type" default:"all" doc:"all|orders|items|customers"`
	Limit int    `query:"limit" default:"10" doc:"Results per category"`
}

type SearchOutput struct {
	Body storage.SearchResult
}

// Config
type ConfigResponse struct {
	SyncInterval             string   `json:"sync_interval"`
	WorkHoursStart           string   `json:"work_hours_start"`
	WorkHoursEnd             string   `json:"work_hours_end"`
	Timezone                 string   `json:"timezone"`
	WorkDays                 []string `json:"work_days"`
	SpreadsheetID            string   `json:"spreadsheet_id"`
	MapTileCacheDir          string   `json:"map_tile_cache_dir"`
	MapTileCacheTTL          string   `json:"map_tile_cache_ttl"`
	MapTileCacheMaxSizeMB    int64    `json:"map_tile_cache_max_size_mb"`
	MapTileInvalidatedAt     string   `json:"map_tile_invalidated_at"`
	MapCartoAPIKeyConfigured bool     `json:"map_carto_api_key_configured"`
	MapOSMAPIKeyConfigured   bool     `json:"map_osm_api_key_configured"`
	MapEsriAPIKeyConfigured  bool     `json:"map_esri_api_key_configured"`
}

type ConfigOutput struct {
	Body ConfigResponse
}

// System
type SystemResponse struct {
	Version       string                       `json:"version"`
	Commit        string                       `json:"commit"`
	BuildDate     string                       `json:"build_date"`
	GoVersion     string                       `json:"go_version"`
	UptimeSeconds int64                        `json:"uptime_seconds"`
	Port          string                       `json:"port"`
	DBDriver      string                       `json:"db_driver"`
	DBPath        string                       `json:"db_path"`
	Database      *storage.DatabaseStatus      `json:"database,omitempty"`
	Tables        map[string]storage.TableStat `json:"tables"`
}

type SystemOutput struct {
	Body SystemResponse
}

// Inputs
type ListOrdersInput struct {
	Customer       string `query:"customer" doc:"Filter by customer name"`
	Date           string `query:"date" doc:"Filter by order date (DD/MM/YYYY)"`
	Tanggal        string `query:"tanggal" doc:"Alias for date filter"`
	From           string `query:"from" doc:"Inclusive order date lower bound (YYYY-MM-DD)"`
	To             string `query:"to" doc:"Inclusive order date upper bound (YYYY-MM-DD)"`
	Area           string `query:"area" doc:"Filter by area / region"`
	Status         string `query:"status" doc:"Filter by dominant item status_order"`
	OrderNumber    string `query:"order_number" doc:"Filter by E-Katalog order ID (EP-...)"`
	EcatalogNumber string `query:"ecatalog_number" doc:"Alias for order_number"`
	Sort           string `query:"sort" doc:"Sort field"`
	OrderBy        string `query:"order_by" doc:"Alias for sort field"`
	Order          string `query:"order" doc:"Sort direction (asc/desc) or sort field"`
	Dir            string `query:"dir" doc:"Sort direction (asc/desc)"`
	Direction      string `query:"direction" doc:"Alias for sort direction"`
	Limit          int    `query:"limit" default:"50" doc:"Max orders to return (max 1000)"`
	Offset         int    `query:"offset" default:"0" doc:"Pagination offset"`
}

func validateISODateBounds(from, to string, requireBoth bool) error {
	if requireBoth && (from == "" || to == "") {
		return errors.New("both from and to are required")
	}
	parseBound := func(name, value string) (time.Time, error) {
		if value == "" {
			return time.Time{}, nil
		}
		parsed, err := time.Parse("2006-01-02", value)
		if err != nil || parsed.Format("2006-01-02") != value {
			return time.Time{}, fmt.Errorf("%s must be a valid YYYY-MM-DD date", name)
		}
		return parsed, nil
	}
	fromDate, err := parseBound("from", from)
	if err != nil {
		return err
	}
	toDate, err := parseBound("to", to)
	if err != nil {
		return err
	}
	if from != "" && to != "" && fromDate.After(toDate) {
		return errors.New("from must not be after to")
	}
	return nil
}

func resolveSortAndOrder(sort, orderBy, order, dir, direction string) (string, string) {
	s := strings.TrimSpace(sort)
	if s == "" {
		s = strings.TrimSpace(orderBy)
	}

	d := strings.TrimSpace(dir)
	if d == "" {
		d = strings.TrimSpace(direction)
	}

	o := strings.TrimSpace(order)
	if strings.EqualFold(o, string(storage.SortAscending)) || strings.EqualFold(o, string(storage.SortDescending)) {
		if d == "" {
			d = o
		}
	} else if o != "" && s == "" {
		s = o
	} else if d == "" {
		d = o
	}

	return s, d
}

type GetOrderByIDInput struct {
	ID string `path:"id" doc:"Order ID (e.g. ORD-0001)"`
}

type ListItemsInput struct {
	Customer          string `query:"customer" doc:"Filter by customer name"`
	NamaBarang        string `query:"nama_barang" doc:"Filter by item name"`
	StatusOrder       string `query:"status_order" doc:"Filter by order status"`
	StatusBarang      string `query:"status_barang" doc:"Filter by item status"`
	StatusBarangOther bool   `query:"status_barang_other" doc:"Filter by status barang not in predefined list"`
	ReadyToDispatch   bool   `query:"ready_to_dispatch" doc:"Filter items ready for dispatch (STOK GUDANG, unfinished, not PENDING, positive remaining)"`
	Date              string `query:"date" doc:"Filter by date"`
	Tanggal           string `query:"tanggal" doc:"Alias for date"`
	OrderNumber       string `query:"order_number" doc:"Filter by E-Katalog order ID"`
	EcatalogNumber    string `query:"ecatalog_number" doc:"Alias for order_number"`
	Sort              string `query:"sort" doc:"Sort field"`
	OrderBy           string `query:"order_by" doc:"Alias for sort field"`
	Order             string `query:"order" doc:"Sort direction (asc/desc) or sort field"`
	Dir               string `query:"dir" doc:"Sort direction (asc/desc)"`
	Direction         string `query:"direction" doc:"Alias for sort direction"`
	Limit             int    `query:"limit" default:"50" doc:"Max items to return"`
	Offset            int    `query:"offset" default:"0" doc:"Pagination offset"`
}

func (s *Server) handleHealth(ctx context.Context, input *struct{}) (*HealthOutput, error) {
	return &HealthOutput{
		Body: HealthResponse{
			Status: string(ResultOK),
		},
	}, nil
}

func (s *Server) handleStatus(ctx context.Context, input *struct{}) (*StatusOutput, error) {
	resp := StatusResponse{
		Status: string(model.WorkerIdle),
	}

	if s.worker != nil {
		ws := s.worker.Status()
		resp.Status = ws.Status
		resp.IsInsideWorkHours = ws.IsInsideWorkHours
		resp.Error = ws.LastError
		if !ws.LastRunTime.IsZero() {
			resp.LastSync = &ws.LastRunTime
		}
		if !ws.NextRunTime.IsZero() {
			resp.NextSync = &ws.NextRunTime
		}
		resp.LastDurationMs = ws.LastDuration.Milliseconds()
	}

	if s.store != nil {
		rec, err := s.store.GetLastSync(ctx)
		if err == nil && rec != nil {
			resp.LastRecord = rec
			if resp.LastSync == nil && !rec.SyncedAt.IsZero() {
				resp.LastSync = &rec.SyncedAt
			}
		}
	}

	return &StatusOutput{Body: resp}, nil
}

func (s *Server) handleSync(ctx context.Context, input *struct{}) (*SyncOutput, error) {
	if s.worker == nil {
		return nil, huma.Error503ServiceUnavailable("sync worker not available")
	}

	if err := s.worker.RunOnce(ctx, true); err != nil {
		return nil, huma.Error500InternalServerError("sync failed: " + err.Error())
	}

	var rec *storage.SyncRecord
	if s.store != nil {
		rec, _ = s.store.GetLastSync(ctx)
	}

	return &SyncOutput{
		Body: SyncResponse{
			Status:  "ok",
			Message: "sync completed successfully",
			Record:  rec,
		},
	}, nil
}

func (s *Server) handleListOrders(ctx context.Context, input *ListOrdersInput) (*OrdersOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	if err := validateISODateBounds(input.From, input.To, false); err != nil {
		return nil, huma.Error400BadRequest("invalid date range", err)
	}

	customer := input.Customer
	date := input.Date
	if date == "" {
		date = input.Tanggal
	}
	area := input.Area
	orderNumber := input.OrderNumber
	if orderNumber == "" {
		orderNumber = input.EcatalogNumber
	}
	limit := input.Limit
	offset := input.Offset

	if limit <= 0 {
		limit = 50
	}
	if limit > 1000 {
		limit = 1000
	}
	if offset < 0 {
		offset = 0
	}

	sortField, sortOrder := resolveSortAndOrder(input.Sort, input.OrderBy, input.Order, input.Dir, input.Direction)
	orders, total, err := s.store.GetOrders(ctx, storage.OrderFilter{
		Customer:       customer,
		Date:           date,
		Tanggal:        date,
		Area:           area,
		Status:         input.Status,
		DateFrom:       input.From,
		DateTo:         input.To,
		OrderNumber:    orderNumber,
		EcatalogNumber: orderNumber,
		Sort:           sortField,
		Order:          sortOrder,
		Limit:          limit,
		Offset:         offset,
	})
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}

	if orders == nil {
		orders = []model.Order{}
	}

	return &OrdersOutput{
		Body: OrdersResponse{
			Total:  total,
			Limit:  limit,
			Offset: offset,
			Orders: orders,
		},
	}, nil
}

func (s *Server) handleGetOrderByID(ctx context.Context, input *GetOrderByIDInput) (*OrderDetailOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}

	order, err := s.store.GetOrderByID(ctx, input.ID)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return nil, huma.Error404NotFound("order not found")
		}
		return nil, huma.Error500InternalServerError(err.Error())
	}

	return &OrderDetailOutput{
		Body: *order,
	}, nil
}

func (s *Server) handleListItems(ctx context.Context, input *ListItemsInput) (*ItemsOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}

	customer := input.Customer
	namaBarang := input.NamaBarang
	statusOrder := input.StatusOrder
	date := input.Date
	if date == "" {
		date = input.Tanggal
	}
	orderNumber := input.OrderNumber
	if orderNumber == "" {
		orderNumber = input.EcatalogNumber
	}
	limit := input.Limit
	offset := input.Offset

	if limit <= 0 {
		limit = 50
	}
	if limit > 1000 {
		limit = 1000
	}
	if offset < 0 {
		offset = 0
	}

	sortField, sortOrder := resolveSortAndOrder(input.Sort, input.OrderBy, input.Order, input.Dir, input.Direction)
	items, total, err := s.store.GetItems(ctx, storage.ItemFilter{
		Customer:          customer,
		NamaBarang:        namaBarang,
		StatusOrder:       statusOrder,
		StatusBarang:      input.StatusBarang,
		StatusBarangOther: input.StatusBarangOther,
		ReadyToDispatch:   input.ReadyToDispatch,
		Date:              date,
		Tanggal:           date,
		OrderNumber:       orderNumber,
		EcatalogNumber:    orderNumber,
		Sort:              sortField,
		Order:             sortOrder,
		Limit:             limit,
		Offset:            offset,
	})
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}

	if items == nil {
		items = []model.NormalizedItem{}
	}

	return &ItemsOutput{
		Body: ItemsResponse{
			Total:  total,
			Limit:  limit,
			Offset: offset,
			Items:  items,
		},
	}, nil
}

// ListDeliveriesInput defines query filters for deliveries.
type ListDeliveriesInput struct {
	Customer       string `query:"customer" doc:"Filter by customer name"`
	NamaBarang     string `query:"nama_barang" doc:"Filter by item name"`
	StatusOrder    string `query:"status_order" doc:"Filter by order status"`
	Date           string `query:"date" doc:"Filter by date"`
	Tanggal        string `query:"tanggal" doc:"Filter by date alias"`
	OrderNumber    string `query:"order_number" doc:"Filter by order number"`
	EcatalogNumber string `query:"ecatalog_number" doc:"Filter by e-katalog number"`
	Sort           string `query:"sort" doc:"Sort field (date, customer, status)"`
	OrderBy        string `query:"order_by" doc:"Alias for sort field"`
	Order          string `query:"order" doc:"Sort direction (asc/desc) or sort field"`
	Dir            string `query:"dir" doc:"Sort direction (asc/desc)"`
	Direction      string `query:"direction" doc:"Alias for sort direction"`
	Limit          int    `query:"limit" default:"25" doc:"Max records to return"`
	Offset         int    `query:"offset" default:"0" doc:"Pagination offset"`
}

// DeliveriesResponse defines the paginated response for delivery shipments.
type DeliveriesResponse struct {
	Total      int                    `json:"total"`
	Limit      int                    `json:"limit"`
	Offset     int                    `json:"offset"`
	Deliveries []storage.DeliveryItem `json:"deliveries"`
}

type DeliveriesOutput struct {
	Body DeliveriesResponse
}

func (s *Server) handleListDeliveries(ctx context.Context, input *ListDeliveriesInput) (*DeliveriesOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}

	customer := input.Customer
	namaBarang := input.NamaBarang
	statusOrder := input.StatusOrder
	date := input.Date
	if date == "" {
		date = input.Tanggal
	}
	orderNumber := input.OrderNumber
	if orderNumber == "" {
		orderNumber = input.EcatalogNumber
	}
	limit := input.Limit
	offset := input.Offset

	if limit <= 0 {
		limit = 50
	}
	if limit > 1000 {
		limit = 1000
	}
	if offset < 0 {
		offset = 0
	}

	sortField, sortOrder := resolveSortAndOrder(input.Sort, input.OrderBy, input.Order, input.Dir, input.Direction)
	deliveries, total, err := s.store.GetDeliveries(ctx, storage.DeliveryFilter{
		Customer:       customer,
		NamaBarang:     namaBarang,
		StatusOrder:    statusOrder,
		Date:           date,
		Tanggal:        date,
		OrderNumber:    orderNumber,
		EcatalogNumber: orderNumber,
		Sort:           sortField,
		Order:          sortOrder,
		Limit:          limit,
		Offset:         offset,
	})
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}

	if deliveries == nil {
		deliveries = []storage.DeliveryItem{}
	}

	return &DeliveriesOutput{
		Body: DeliveriesResponse{
			Total:      total,
			Limit:      limit,
			Offset:     offset,
			Deliveries: deliveries,
		},
	}, nil
}

type DeliveryStatsOutput struct {
	Body storage.DeliveryStats
}

func (s *Server) handleGetDeliveryStats(ctx context.Context, input *struct{}) (*DeliveryStatsOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	stats, err := s.store.GetDeliveryStats(ctx)
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}
	return &DeliveryStatsOutput{Body: *stats}, nil
}

func (s *Server) handleGetStats(ctx context.Context, input *struct{}) (*StatsOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}

	stats, err := s.store.GetStats(ctx)
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}

	return &StatsOutput{
		Body: *stats,
	}, nil
}

func (s *Server) handleGetDashboardSummary(ctx context.Context, input *DashboardSummaryInput) (*DashboardSummaryOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	if err := validateISODateBounds(input.From, input.To, true); err != nil {
		return nil, huma.Error400BadRequest("invalid date range", err)
	}
	summary, err := s.store.GetDashboardSummary(ctx, input.From, input.To)
	if err != nil {
		return nil, huma.Error500InternalServerError("failed to get dashboard summary", err)
	}
	return &DashboardSummaryOutput{Body: *summary}, nil
}

func (s *Server) handleGetDashboardStatusTrend(ctx context.Context, input *DashboardTrendInput) (*DashboardTrendOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	if err := validateISODateBounds(input.From, input.To, true); err != nil {
		return nil, huma.Error400BadRequest("invalid date range", err)
	}
	points, err := s.store.GetOrderStatusTrend(ctx, input.From, input.To)
	if err != nil {
		return nil, huma.Error500InternalServerError("failed to get dashboard status trend", err)
	}
	return &DashboardTrendOutput{Body: DashboardTrendResponse{Points: points}}, nil
}

func (s *Server) handleGetDashboardStatusChanges(ctx context.Context, input *DashboardTrendInput) (*DashboardStatusChangesOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	if err := validateISODateBounds(input.From, input.To, true); err != nil {
		return nil, huma.Error400BadRequest("invalid date range", err)
	}
	points, err := s.store.GetDailyOrderStatusChanges(ctx, input.From, input.To)
	if err != nil {
		return nil, huma.Error500InternalServerError("failed to get dashboard status changes", err)
	}
	return &DashboardStatusChangesOutput{Body: struct {
		Points []storage.OrderStatusChangePoint `json:"points"`
	}{Points: points}}, nil
}

func (s *Server) handleGetDashboardOperations(ctx context.Context, input *struct{}) (*DashboardOperationsOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	ops, err := s.store.GetDashboardOperations(ctx)
	if err != nil {
		return nil, huma.Error500InternalServerError("failed to get dashboard operations", err)
	}
	return &DashboardOperationsOutput{Body: *ops}, nil
}

func (s *Server) handleGetDashboardPressure(ctx context.Context, input *DashboardPressureInput) (*DashboardPressureOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	if err := validateISODateBounds(input.From, input.To, true); err != nil {
		return nil, huma.Error400BadRequest("invalid date range", err)
	}
	pressure, err := s.store.GetDashboardPressure(ctx, input.From, input.To)
	if err != nil {
		return nil, huma.Error500InternalServerError("failed to get dashboard pressure", err)
	}
	return &DashboardPressureOutput{Body: *pressure}, nil
}

func (s *Server) handleListSyncHistory(ctx context.Context, input *ListSyncHistoryInput) (*SyncHistoryOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	limit := input.Limit
	if limit <= 0 {
		limit = 10
	}
	if limit > 100 {
		limit = 100
	}
	offset := input.Offset
	if offset < 0 {
		offset = 0
	}

	records, total, err := s.store.GetSyncHistory(ctx, limit, offset)
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}
	return &SyncHistoryOutput{
		Body: SyncHistoryResponse{
			Total:   total,
			Limit:   limit,
			Offset:  offset,
			Records: records,
		},
	}, nil
}

func (s *Server) handleListCustomers(ctx context.Context, input *ListCustomersInput) (*CustomersOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	limit := input.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 1000 {
		limit = 1000
	}
	offset := input.Offset
	if offset < 0 {
		offset = 0
	}

	custs, total, err := s.store.GetCustomers(ctx, input.Search, input.Area, limit, offset)
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}
	return &CustomersOutput{
		Body: CustomersResponse{
			Total:     total,
			Limit:     limit,
			Offset:    offset,
			Customers: custs,
		},
	}, nil
}

type GetCustomerByNameInput struct {
	Name string `path:"name" doc:"Customer name (URL-encoded)"`
}

type CustomerDetailOutput struct {
	Body storage.CustomerSummary
}

func (s *Server) handleGetCustomerByName(ctx context.Context, input *GetCustomerByNameInput) (*CustomerDetailOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	name := strings.TrimSpace(input.Name)
	if unescaped, err := url.PathUnescape(name); err == nil && unescaped != "" {
		name = strings.TrimSpace(unescaped)
	}
	if name == "" {
		return nil, huma.Error400BadRequest("customer name cannot be empty")
	}
	cs, err := s.store.GetCustomerByName(ctx, name)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return nil, huma.Error404NotFound("customer not found")
		}
		return nil, huma.Error500InternalServerError(err.Error())
	}
	return &CustomerDetailOutput{Body: *cs}, nil
}

func (s *Server) handleListAreas(ctx context.Context, input *struct{}) (*AreasOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	areas, err := s.store.GetAreas(ctx)
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}
	return &AreasOutput{
		Body: AreasResponse{
			Total: len(areas),
			Areas: areas,
		},
	}, nil
}

func (s *Server) handleSearch(ctx context.Context, input *SearchInput) (*SearchOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	access := accessFromContext(ctx)
	if access == nil {
		return nil, huma.Error401Unauthorized("authentication required")
	}
	var allowed storage.SearchCategories
	if access.principal.Can(model.PermOrderRead) {
		allowed |= storage.SearchOrdersCategory
	}
	if access.principal.Can(model.PermItemRead) {
		allowed |= storage.SearchItemsCategory
	}
	if access.principal.Can(model.PermCustomerRead) {
		allowed |= storage.SearchCustomersCategory
	}
	var requested storage.SearchCategories
	switch storage.SearchType(input.Type) {
	case "", storage.SearchTypeAll:
		requested = allowed
	case storage.SearchTypeOrders:
		requested = storage.SearchOrdersCategory
	case storage.SearchTypeItems:
		requested = storage.SearchItemsCategory
	case storage.SearchTypeCustomers:
		requested = storage.SearchCustomersCategory
	default:
		return nil, huma.Error400BadRequest("invalid search type")
	}
	if requested == 0 || requested&allowed != requested {
		return nil, huma.Error403Forbidden("insufficient permissions")
	}
	res, err := s.store.SearchAll(ctx, input.Q, requested, input.Limit)
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}
	return &SearchOutput{
		Body: *res,
	}, nil
}

func (s *Server) handleConfig(ctx context.Context, input *struct{}) (*ConfigOutput, error) {
	cfg := s.appConfig
	if cfg == nil {
		def := config.DefaultConfig()
		cfg = &def
	}
	invalidatedAt := ""
	if s.tileCache != nil {
		if ts := s.tileCache.InvalidatedAt(); !ts.IsZero() {
			invalidatedAt = ts.UTC().Format(time.RFC3339)
		}
	}
	spreadsheetID := ""
	if s.store != nil {
		if id, err := s.store.ReadSheetsSpreadsheetID(ctx); err == nil {
			spreadsheetID = id
		}
	}
	if s.sheetsConnection != nil {
		if id, err := s.sheetsConnection.SpreadsheetID(ctx); err == nil {
			spreadsheetID = id
		}
	}
	resp := ConfigResponse{
		SyncInterval:             cfg.SyncInterval.String(),
		WorkHoursStart:           cfg.WorkHoursStart,
		WorkHoursEnd:             cfg.WorkHoursEnd,
		Timezone:                 cfg.Timezone,
		WorkDays:                 []string{string(model.WeekdayMonday), string(model.WeekdayTuesday), string(model.WeekdayWednesday), string(model.WeekdayThursday), string(model.WeekdayFriday), string(model.WeekdaySaturday)},
		SpreadsheetID:            spreadsheetID,
		MapTileCacheDir:          cfg.MapTileCacheDir,
		MapTileCacheTTL:          cfg.MapTileCacheTTL.String(),
		MapTileCacheMaxSizeMB:    cfg.MapTileCacheMaxSizeMB,
		MapTileInvalidatedAt:     invalidatedAt,
		MapCartoAPIKeyConfigured: s.tileCache != nil && s.tileCache.HasProviderKey("carto"),
		MapOSMAPIKeyConfigured:   s.tileCache != nil && s.tileCache.HasProviderKey("osm"),
		MapEsriAPIKeyConfigured:  s.tileCache != nil && s.tileCache.HasProviderKey("satellite"),
	}
	return &ConfigOutput{Body: resp}, nil
}

func (s *Server) handleSystem(ctx context.Context, input *struct{}) (*SystemOutput, error) {
	cfg := s.appConfig
	port := "8080"
	dbDriver := string(storage.SQLite)
	dbPath := "data/warehouse.db"
	if cfg != nil {
		port = cfg.Port
		if strings.TrimSpace(cfg.DBDriver) != "" {
			dbDriver = strings.TrimSpace(cfg.DBDriver)
		}
		if dbDriver == string(storage.Postgres) {
			dbPath = ""
		} else if strings.TrimSpace(cfg.DBPath) != "" {
			dbPath = cfg.DBPath
		}
	}

	var tables map[string]storage.TableStat
	var dbStatus *storage.DatabaseStatus
	if s.store != nil {
		if st, err := s.store.GetDatabaseStatus(ctx); err == nil && st != nil {
			dbStatus = st
			if st.Driver != "" {
				dbDriver = st.Driver
			}
			if st.Location != "" {
				dbPath = st.Location
			}
		}
		tStats, err := s.store.GetTableStats(ctx)
		if err == nil {
			tables = tStats
		}
	}
	if tables == nil {
		tables = make(map[string]storage.TableStat)
	}

	uptime := int64(0)
	if !s.startTime.IsZero() {
		uptime = int64(time.Since(s.startTime).Seconds())
	}

	resp := SystemResponse{
		Version:       version.Version,
		Commit:        version.Commit,
		BuildDate:     version.Date,
		GoVersion:     runtime.Version(),
		UptimeSeconds: uptime,
		Port:          port,
		DBDriver:      dbDriver,
		DBPath:        dbPath,
		Database:      dbStatus,
		Tables:        tables,
	}
	return &SystemOutput{Body: resp}, nil
}

func (s *Server) handleExportItems(c fiber.Ctx) error {
	if s.store == nil {
		return c.Status(fiber.StatusServiceUnavailable).SendString("storage service not available")
	}

	customer := c.Query("customer")
	namaBarang := c.Query("nama_barang")
	statusOrder := c.Query("status_order")
	statusBarang := c.Query("status_barang")
	statusBarangOther := c.Query("status_barang_other") == "true" || strings.EqualFold(statusBarang, "other")
	sortField := c.Query("sort")
	sortOrder := c.Query("order")
	date := c.Query("date")
	if date == "" {
		date = c.Query("tanggal")
	}
	readyToDispatch := c.Query("ready_to_dispatch") == "true"

	items, _, err := s.store.GetItems(c.Context(), storage.ItemFilter{
		Customer:          customer,
		NamaBarang:        namaBarang,
		StatusOrder:       statusOrder,
		StatusBarang:      statusBarang,
		StatusBarangOther: statusBarangOther,
		ReadyToDispatch:   readyToDispatch,
		Date:              date,
		Tanggal:           date,
		Sort:              sortField,
		Order:             sortOrder,
		Limit:             0,
	})
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).SendString(err.Error())
	}

	c.Set("Content-Type", "text/csv; charset=utf-8")
	c.Set("Content-Disposition", `attachment; filename="items.csv"`)

	writer := csv.NewWriter(c)
	header := []string{
		"Row", "Order Number", "Tanggal", "Customer", "Area",
		"Nama Barang", "Jumlah", "Satuan", "Status Order", "Status Barang",
		"Tanggal Pengiriman", "Lead Time", "Jumlah Terkirim", "Belum Terkirim",
		"Keterangan", "Catatan",
	}
	if err := writer.Write(header); err != nil {
		return err
	}

	for _, it := range items {
		dateStr := ""
		if !it.Tanggal.IsZero() {
			dateStr = it.Tanggal.UTC().Format("2006-01-02")
		}
		row := []string{
			strconv.Itoa(it.RowIndex),
			it.OrderNumber,
			dateStr,
			it.Customer,
			it.Area,
			it.NamaBarang,
			it.Jumlah,
			it.Satuan,
			it.StatusOrder,
			it.StatusBarang,
			it.TanggalPengiriman,
			it.LeadTimePengiriman,
			it.JumlahTerkirim,
			it.BelumTerkirim,
			it.Keterangan,
			it.Catatan,
		}
		if err := writer.Write(row); err != nil {
			return err
		}
	}

	writer.Flush()
	return writer.Error()
}
func (s *Server) handleExportCustomerAliases(c fiber.Ctx) error {
	if s.store == nil {
		return c.Status(fiber.StatusServiceUnavailable).SendString("storage service not available")
	}

	jsonData, err := s.store.ExportCustomerAliasesJSON(c.Context())
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).SendString(err.Error())
	}

	c.Set("Content-Type", "application/json; charset=utf-8")
	c.Set("Content-Disposition", `attachment; filename="customer-aliases.json"`)
	c.Set("Cache-Control", "no-store")

	return c.Send(jsonData)
}

func (s *Server) handleImportCustomerAliases(c fiber.Ctx) error {
	if s.store == nil {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"error": "storage service not available"})
	}

	mode := c.Query("mode", string(storage.AliasMerge))
	if mode == "" {
		mode = string(storage.AliasMerge)
	}
	normMode := strings.ToLower(strings.TrimSpace(mode))
	if storage.AliasImportMode(normMode) != storage.AliasMerge && storage.AliasImportMode(normMode) != storage.AliasReplace {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": fmt.Sprintf("invalid import mode %q: must be merge or replace", mode)})
	}

	const maxImportSize = 5 << 20 // 5MB

	var data []byte
	ct := c.Get("Content-Type")

	if strings.HasPrefix(ct, "multipart/form-data") {
		file, err := c.FormFile("file")
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "missing file in multipart request"})
		}
		if file.Size > maxImportSize {
			return c.Status(fiber.StatusRequestEntityTooLarge).JSON(fiber.Map{"error": "import file too large (max 5MB)"})
		}
		f, err := file.Open()
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "failed to open uploaded file"})
		}
		defer f.Close()

		data, err = io.ReadAll(io.LimitReader(f, maxImportSize+1))
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "failed to read uploaded file"})
		}
		if int64(len(data)) > maxImportSize {
			return c.Status(fiber.StatusRequestEntityTooLarge).JSON(fiber.Map{"error": "import file too large (max 5MB)"})
		}
	} else {
		body := c.Body()
		if int64(len(body)) > maxImportSize {
			return c.Status(fiber.StatusRequestEntityTooLarge).JSON(fiber.Map{"error": "import file too large (max 5MB)"})
		}
		data = body
	}

	res, err := s.store.ImportCustomerAliasesJSON(c.Context(), data, normMode)
	if err != nil {
		if errors.Is(err, storage.ErrValidation) {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	errorsList := res.Errors
	if errorsList == nil {
		errorsList = []string{}
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":   string(ResultOK),
		"imported": res.Imported,
		"skipped":  res.Skipped,
		"errors":   errorsList,
	})
}

func (s *Server) handleSyncSSE(c fiber.Ctx) error {
	access := accessFromContext(c.Context())
	if access == nil {
		return fiber.NewError(fiber.StatusUnauthorized, "authentication required")
	}
	if s.worker == nil {
		return c.Status(fiber.StatusServiceUnavailable).SendString("worker service not available")
	}

	c.Set("Content-Type", "text/event-stream")
	c.Set("Cache-Control", "no-store")
	c.Set("Connection", "close")
	c.Set("X-Accel-Buffering", "no")

	identity, expiresAt, userID := access.identity, access.expiresAt, access.principal.User.ID
	identity.Email = strings.Clone(identity.Email)
	conn := c.RequestCtx().Conn()

	return c.SendStreamWriter(func(w *bufio.Writer) {
		ch := s.worker.Subscribe()
		defer s.worker.Unsubscribe(ch)

		heartbeat := time.NewTicker(15 * time.Second)
		defer heartbeat.Stop()
		var expiry <-chan time.Time
		if !identity.AuthDisabled {
			timer := time.NewTimer(time.Until(expiresAt))
			defer timer.Stop()
			expiry = timer.C
		}
		allowed := func() bool {
			if identity.AuthDisabled {
				return true
			}
			remaining := time.Until(expiresAt)
			if remaining <= 0 {
				return false
			}
			ctx, cancel := context.WithTimeout(context.Background(), min(remaining, 5*time.Second))
			defer cancel()
			p, err := s.resolveCurrentUser(ctx, identity)
			return err == nil && p != nil && p.User.ID == userID && p.Can(model.PermSyncRead) && time.Now().Before(expiresAt)
		}
		// The stream writer feeds a pipe; deadline the actual client connection
		// so a blocked socket also releases the pipe and subscription.
		setWriteDeadline := func() bool {
			deadline := time.Now().Add(5 * time.Second)
			if !identity.AuthDisabled && expiresAt.Before(deadline) {
				deadline = expiresAt
			}
			return conn.SetWriteDeadline(deadline) == nil
		}
		send := func(evt worker.SyncEvent) bool {
			if !allowed() {
				return false
			}
			data, err := json.Marshal(evt)
			if err != nil {
				return false
			}
			if !setWriteDeadline() {
				return false
			}
			_, err = fmt.Fprintf(w, "event: sync\ndata: %s\n\n", data)
			return err == nil && w.Flush() == nil
		}
		if !send(worker.SyncEvent{Status: s.worker.Status().Status}) {
			return
		}
		for {
			select {
			case evt, ok := <-ch:
				if !ok || !send(evt) {
					return
				}
			case <-heartbeat.C:
				if !allowed() || !setWriteDeadline() {
					return
				}
				if _, err := w.WriteString(": keep-alive\n\n"); err != nil || w.Flush() != nil {
					return
				}
			case <-expiry:
				return
			}
		}
	})
}

// CustomerAliasesResponse defines the payload for customer aliases.
type CustomerAliasesResponse struct {
	Groups []storage.CustomerAliasGroup `json:"groups"`
}

type CustomerAliasesOutput struct {
	Body CustomerAliasesResponse
}

type SetCustomerAliasInput struct {
	Body struct {
		Alias     string `json:"alias" doc:"Variant spelling alias" example:"PKU Muhammadiyah"`
		Canonical string `json:"canonical" doc:"Canonical customer name" example:"RS PKU Muhammadiyah"`
		Area      string `json:"area,omitempty" doc:"Linked area for this customer" example:"Lombok Barat"`
	}
}

type DeleteCustomerAliasInput struct {
	Alias string `path:"alias" doc:"Variant spelling alias to remove"`
}

type StatusOKResponse struct {
	Status string `json:"status" example:"ok"`
}

type StatusOKOutput struct {
	Body StatusOKResponse
}

func (s *Server) handleGetCustomerAliases(ctx context.Context, input *struct{}) (*CustomerAliasesOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	groups, err := s.store.GetCustomerAliasesGrouped(ctx)
	if err != nil {
		return nil, huma.Error500InternalServerError("failed to get customer aliases", err)
	}
	return &CustomerAliasesOutput{
		Body: CustomerAliasesResponse{
			Groups: groups,
		},
	}, nil
}

func (s *Server) handleSetCustomerAlias(ctx context.Context, input *SetCustomerAliasInput) (*StatusOKOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	alias := strings.TrimSpace(input.Body.Alias)
	canonical := strings.TrimSpace(input.Body.Canonical)
	area := strings.TrimSpace(input.Body.Area)
	if alias == "" || canonical == "" {
		return nil, huma.Error400BadRequest("alias and canonical cannot be empty")
	}
	if alias == canonical {
		return nil, huma.Error400BadRequest("alias cannot be equal to canonical name")
	}

	if err := s.store.SetCustomerAlias(ctx, alias, canonical, area); err != nil {
		return nil, huma.Error500InternalServerError("failed to set customer alias", err)
	}
	return &StatusOKOutput{
		Body: StatusOKResponse{Status: string(ResultOK)},
	}, nil
}

func (s *Server) handleDeleteCustomerAlias(ctx context.Context, input *DeleteCustomerAliasInput) (*StatusOKOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	alias := strings.TrimSpace(input.Alias)
	if unescaped, err := url.PathUnescape(alias); err == nil && unescaped != "" {
		alias = strings.TrimSpace(unescaped)
	}
	if alias == "" {
		return nil, huma.Error400BadRequest("alias cannot be empty")
	}

	if err := s.store.DeleteCustomerAlias(ctx, alias); err != nil {
		return nil, huma.Error500InternalServerError("failed to delete customer alias", err)
	}
	return &StatusOKOutput{
		Body: StatusOKResponse{Status: string(ResultOK)},
	}, nil
}

// SetCustomerLocationInput defines the request body for setting or clearing customer coordinates and contact details.
type SetCustomerLocationInput struct {
	Body struct {
		Customer       string   `json:"customer" doc:"Customer name (canonical or active order customer)" example:"RSUD Provinsi NTB"`
		Latitude       *float64 `json:"latitude,omitempty" doc:"WGS84 latitude (-90 to 90); omit or null with longitude to clear"`
		Longitude      *float64 `json:"longitude,omitempty" doc:"WGS84 longitude (-180 to 180); omit or null with latitude to clear"`
		Address        *string  `json:"address,omitempty" doc:"Customer delivery street address"`
		RecipientName  *string  `json:"recipient_name,omitempty" doc:"Recipient contact name"`
		RecipientPhone *string  `json:"recipient_phone,omitempty" doc:"Recipient contact phone"`
	}
}

func (s *Server) handleSetCustomerLocation(ctx context.Context, input *SetCustomerLocationInput) (*StatusOKOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	if input.Body.Address == nil && input.Body.RecipientName == nil && input.Body.RecipientPhone == nil {
		if err := s.store.SetCustomerLocation(ctx, input.Body.Customer, input.Body.Latitude, input.Body.Longitude); err != nil {
			if errors.Is(err, storage.ErrValidation) {
				return nil, huma.Error400BadRequest(err.Error())
			}
			return nil, huma.Error500InternalServerError("failed to set customer location", err)
		}
	} else {
		existing, err := s.store.GetCustomerLocationRow(ctx, input.Body.Customer)
		if err != nil {
			if errors.Is(err, storage.ErrValidation) {
				return nil, huma.Error400BadRequest(err.Error())
			}
			return nil, huma.Error500InternalServerError("failed to load customer details", err)
		}
		var addr, recName, recPhone string
		if existing != nil {
			addr = existing.Address
			recName = existing.RecipientName
			recPhone = existing.RecipientPhone
		}
		if input.Body.Address != nil {
			addr = *input.Body.Address
		}
		if input.Body.RecipientName != nil {
			recName = *input.Body.RecipientName
		}
		if input.Body.RecipientPhone != nil {
			recPhone = *input.Body.RecipientPhone
		}
		if err := s.store.SetCustomerDetails(ctx, input.Body.Customer, input.Body.Latitude, input.Body.Longitude, addr, recName, recPhone); err != nil {
			if errors.Is(err, storage.ErrValidation) {
				return nil, huma.Error400BadRequest(err.Error())
			}
			return nil, huma.Error500InternalServerError("failed to set customer details", err)
		}
	}
	return &StatusOKOutput{
		Body: StatusOKResponse{Status: string(ResultOK)},
	}, nil
}

type SenderInfoOutput struct {
	Body model.SenderInfo
}

type SetSenderInfoInput struct {
	Body model.SenderInfo
}

var senderSettingKeys = []string{
	model.SettingSenderCompanyName,
	model.SettingSenderAddress,
	model.SettingSenderName,
	model.SettingSenderPhone,
}

func (s *Server) handleGetSenderInfo(ctx context.Context, input *struct{}) (*SenderInfoOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	vals, err := s.store.GetAppSettings(ctx, senderSettingKeys)
	if err != nil {
		return nil, huma.Error500InternalServerError("failed to load sender info", err)
	}
	return &SenderInfoOutput{
		Body: model.SenderInfo{
			CompanyName: vals[model.SettingSenderCompanyName],
			Address:     vals[model.SettingSenderAddress],
			Name:        vals[model.SettingSenderName],
			Phone:       vals[model.SettingSenderPhone],
		},
	}, nil
}

func (s *Server) handleSetSenderInfo(ctx context.Context, input *SetSenderInfoInput) (*SenderInfoOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	info := model.SenderInfo{
		CompanyName: strings.TrimSpace(input.Body.CompanyName),
		Address:     strings.TrimSpace(input.Body.Address),
		Name:        strings.TrimSpace(input.Body.Name),
		Phone:       strings.TrimSpace(input.Body.Phone),
	}
	err := s.store.SetAppSettings(ctx, map[string]string{
		model.SettingSenderCompanyName: info.CompanyName,
		model.SettingSenderAddress:     info.Address,
		model.SettingSenderName:        info.Name,
		model.SettingSenderPhone:       info.Phone,
	})
	if err != nil {
		return nil, huma.Error500InternalServerError("failed to save sender info", err)
	}
	return &SenderInfoOutput{Body: info}, nil
}

// WorkdayPoliciesResponse defines the payload for workday policies.
type WorkdayPoliciesResponse struct {
	Policies []model.WorkdayPolicy `json:"policies"`
}

type WorkdayPoliciesOutput struct {
	Body WorkdayPoliciesResponse
}

type SetWorkdayPolicyOutput struct {
	Body struct {
		Policy model.WorkdayPolicy `json:"policy"`
	}
}

type SetWorkdayPolicyInput struct {
	Body struct {
		WorkDays []string `json:"work_days" doc:"Canonical English weekday names (Monday..Sunday)"`
	}
}

var canonicalWeekdaySet = map[string]bool{
	string(model.WeekdayMonday):    true,
	string(model.WeekdayTuesday):   true,
	string(model.WeekdayWednesday): true,
	string(model.WeekdayThursday):  true,
	string(model.WeekdayFriday):    true,
	string(model.WeekdaySaturday):  true,
	string(model.WeekdaySunday):    true,
}

func (s *Server) handleGetWorkdayPolicies(ctx context.Context, input *struct{}) (*WorkdayPoliciesOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	policies, err := s.store.GetWorkdayPolicies(ctx)
	if err != nil {
		return nil, huma.Error500InternalServerError("failed to get workday policies", err)
	}
	return &WorkdayPoliciesOutput{
		Body: WorkdayPoliciesResponse{
			Policies: policies,
		},
	}, nil
}

func (s *Server) handleSetWorkdayPolicy(ctx context.Context, input *SetWorkdayPolicyInput) (*SetWorkdayPolicyOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}

	days := input.Body.WorkDays
	if len(days) == 0 {
		return nil, huma.Error400BadRequest("work_days cannot be empty")
	}

	seen := make(map[string]bool)
	var validatedDays []string
	for _, day := range days {
		dayTrimmed := strings.TrimSpace(day)
		if !canonicalWeekdaySet[dayTrimmed] {
			return nil, huma.Error400BadRequest(fmt.Sprintf("invalid weekday name %q, must be canonical English name (e.g. Monday)", day))
		}
		if seen[dayTrimmed] {
			return nil, huma.Error400BadRequest(fmt.Sprintf("duplicate weekday %q", dayTrimmed))
		}
		seen[dayTrimmed] = true
		validatedDays = append(validatedDays, dayTrimmed)
	}

	tzStr := config.DefaultConfig().Timezone
	if s.appConfig != nil && strings.TrimSpace(s.appConfig.Timezone) != "" {
		tzStr = s.appConfig.Timezone
	}
	loc, err := worker.ParseTimezone(tzStr)
	if err != nil {
		loc = time.UTC
	}
	effectiveFrom := time.Now().In(loc).Format("2006-01-02")

	if err := s.store.SetWorkdayPolicy(ctx, effectiveFrom, validatedDays); err != nil {
		return nil, huma.Error500InternalServerError("failed to set workday policy", err)
	}

	out := &SetWorkdayPolicyOutput{}
	out.Body.Policy = model.WorkdayPolicy{EffectiveFrom: effectiveFrom, WorkDays: validatedDays}
	return out, nil
}

type PageDesignsOutput struct {
	Body struct {
		Designs []model.PageDesign `json:"designs"`
	}
}

type CreatePageDesignOutput struct {
	Body struct {
		Status string `json:"status"`
		ID     int64  `json:"id"`
	}
}

type CreatePageDesignInput struct {
	Body model.PageDesign
}

type UpdatePageDesignInput struct {
	ID   int64 `path:"id" doc:"Page design ID"`
	Body model.PageDesign
}

type DeletePageDesignInput struct {
	ID int64 `path:"id" doc:"Page design ID"`
}

func validatePageDesign(d *model.PageDesign) error {
	d.Name = strings.TrimSpace(d.Name)
	if d.Name == "" {
		return huma.Error400BadRequest("name cannot be empty")
	}
	if d.LabelWidthMM <= 0 {
		return huma.Error400BadRequest("label_width_mm must be greater than 0")
	}
	if d.LabelHeightMM <= 0 {
		return huma.Error400BadRequest("label_height_mm must be greater than 0")
	}
	if d.Cols < 1 {
		return huma.Error400BadRequest("cols must be at least 1")
	}
	if d.Rows < 1 {
		return huma.Error400BadRequest("rows must be at least 1")
	}
	if d.PaperWidthMM < 0 {
		return huma.Error400BadRequest("paper_width_mm cannot be negative")
	}
	if d.PaperHeightMM < 0 {
		return huma.Error400BadRequest("paper_height_mm cannot be negative")
	}
	if d.PaperWidthMM == 0 {
		d.PaperWidthMM = 210
	}
	if d.PaperHeightMM == 0 {
		d.PaperHeightMM = 297
	}
	d.Paper = strings.TrimSpace(d.Paper)
	if d.Paper == "" {
		d.Paper = "A4"
	}
	if d.Settings == nil {
		defaults := model.DefaultBarcodePresetSettings()
		d.Settings = &defaults
	} else {
		settings := d.Settings
		switch model.BarcodeSymbology(settings.Symbology) {
		case model.BarcodeCode128, model.BarcodeCode39, model.BarcodeEAN13, model.BarcodeQRCode, model.BarcodeDataMatrix:
		default:
			return huma.Error400BadRequest("settings.symbology is invalid")
		}
		switch model.BarcodeHeight(settings.BarcodeHeight) {
		case model.BarcodeHeightCompact, model.BarcodeHeightMedium, model.BarcodeHeightLarge:
		default:
			return huma.Error400BadRequest("settings.barcode_height is invalid")
		}
		switch model.BarcodeFontSize(settings.FontSize) {
		case model.BarcodeFontSmall, model.BarcodeFontMedium, model.BarcodeFontLarge:
		default:
			return huma.Error400BadRequest("settings.font_size is invalid")
		}
		switch model.BarcodeQuantityMode(settings.QtyMode) {
		case model.BarcodeQuantitySingle, model.BarcodeQuantityMultiply:
		default:
			return huma.Error400BadRequest("settings.qty_mode is invalid")
		}
		if settings.SkipCount == nil || settings.ShowScreenBorder == nil || settings.Zoom == nil {
			return huma.Error400BadRequest("all settings fields are required")
		}
		if *settings.SkipCount < 0 || *settings.SkipCount > 50 {
			return huma.Error400BadRequest("settings.skip_count must be between 0 and 50")
		}
		if math.IsNaN(*settings.Zoom) || math.IsInf(*settings.Zoom, 0) || *settings.Zoom < 0.5 || *settings.Zoom > 1.5 {
			return huma.Error400BadRequest("settings.zoom must be between 0.5 and 1.5")
		}
	}
	return nil
}

func (s *Server) handleGetPageDesigns(ctx context.Context, input *struct{}) (*PageDesignsOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	designs, err := s.store.GetPageDesigns(ctx)
	if err != nil {
		return nil, huma.Error500InternalServerError("failed to get page designs", err)
	}
	out := &PageDesignsOutput{}
	out.Body.Designs = designs
	return out, nil
}

func (s *Server) handleCreatePageDesign(ctx context.Context, input *CreatePageDesignInput) (*CreatePageDesignOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	design := input.Body
	if err := validatePageDesign(&design); err != nil {
		return nil, err
	}
	id, err := s.store.CreatePageDesign(ctx, design)
	if err != nil {
		return nil, huma.Error500InternalServerError("failed to create page design", err)
	}
	out := &CreatePageDesignOutput{}
	out.Body.Status = "ok"
	out.Body.ID = id
	return out, nil
}

func (s *Server) handleUpdatePageDesign(ctx context.Context, input *UpdatePageDesignInput) (*StatusOKOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	if input.ID <= 0 {
		return nil, huma.Error400BadRequest("invalid page design id")
	}
	design := input.Body
	if err := validatePageDesign(&design); err != nil {
		return nil, err
	}
	if err := s.store.UpdatePageDesign(ctx, input.ID, design); err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return nil, huma.Error404NotFound(fmt.Sprintf("page design %d not found", input.ID))
		}
		return nil, huma.Error500InternalServerError("failed to update page design", err)
	}
	return &StatusOKOutput{
		Body: StatusOKResponse{Status: string(ResultOK)},
	}, nil
}

func (s *Server) handleDeletePageDesign(ctx context.Context, input *DeletePageDesignInput) (*StatusOKOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	if input.ID <= 0 {
		return nil, huma.Error400BadRequest("invalid page design id")
	}
	if err := s.store.DeletePageDesign(ctx, input.ID); err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return nil, huma.Error404NotFound(fmt.Sprintf("page design %d not found", input.ID))
		}
		return nil, huma.Error500InternalServerError("failed to delete page design", err)
	}
	return &StatusOKOutput{
		Body: StatusOKResponse{Status: string(ResultOK)},
	}, nil
}

type LabelLayoutPresetsOutput struct {
	Body struct {
		Presets []model.LabelLayoutPreset `json:"presets"`
	}
}

type CreateLabelLayoutPresetOutput struct {
	Body struct {
		Status string `json:"status"`
		ID     int64  `json:"id"`
	}
}

type CreateLabelLayoutPresetInput struct {
	Body model.LabelLayoutPreset
}

type UpdateLabelLayoutPresetInput struct {
	ID   int64 `path:"id" doc:"Label layout preset ID"`
	Body model.LabelLayoutPreset
}

type LabelLayoutPresetIDInput struct {
	ID int64 `path:"id" doc:"Label layout preset ID"`
}

func validateLabelLayoutPreset(preset *model.LabelLayoutPreset) error {
	preset.Name = strings.TrimSpace(preset.Name)
	if preset.Name == "" {
		return huma.Error400BadRequest("name cannot be empty")
	}
	if !json.Valid([]byte(preset.LabelLayout)) {
		return huma.Error400BadRequest("label_layout must be valid JSON")
	}
	return nil
}

func (s *Server) handleGetLabelLayoutPresets(ctx context.Context, input *struct{}) (*LabelLayoutPresetsOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	presets, err := s.store.GetLabelLayoutPresets(ctx)
	if err != nil {
		return nil, huma.Error500InternalServerError("failed to get label layout presets", err)
	}
	out := &LabelLayoutPresetsOutput{}
	out.Body.Presets = presets
	return out, nil
}

func (s *Server) handleCreateLabelLayoutPreset(ctx context.Context, input *CreateLabelLayoutPresetInput) (*CreateLabelLayoutPresetOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	preset := input.Body
	if err := validateLabelLayoutPreset(&preset); err != nil {
		return nil, err
	}
	id, err := s.store.CreateLabelLayoutPreset(ctx, preset)
	if err != nil {
		return nil, huma.Error500InternalServerError("failed to create label layout preset", err)
	}
	out := &CreateLabelLayoutPresetOutput{}
	out.Body.Status = "ok"
	out.Body.ID = id
	return out, nil
}

func (s *Server) handleUpdateLabelLayoutPreset(ctx context.Context, input *UpdateLabelLayoutPresetInput) (*StatusOKOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	if input.ID <= 0 {
		return nil, huma.Error400BadRequest("invalid label layout preset id")
	}
	preset := input.Body
	if err := validateLabelLayoutPreset(&preset); err != nil {
		return nil, err
	}
	if err := s.store.UpdateLabelLayoutPreset(ctx, input.ID, preset); err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return nil, huma.Error404NotFound(fmt.Sprintf("label layout preset %d not found", input.ID))
		}
		return nil, huma.Error500InternalServerError("failed to update label layout preset", err)
	}
	return &StatusOKOutput{Body: StatusOKResponse{Status: string(ResultOK)}}, nil
}

func (s *Server) handleDeleteLabelLayoutPreset(ctx context.Context, input *LabelLayoutPresetIDInput) (*StatusOKOutput, error) {
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	if input.ID <= 0 {
		return nil, huma.Error400BadRequest("invalid label layout preset id")
	}
	if err := s.store.DeleteLabelLayoutPreset(ctx, input.ID); err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return nil, huma.Error404NotFound(fmt.Sprintf("label layout preset %d not found", input.ID))
		}
		return nil, huma.Error500InternalServerError("failed to delete label layout preset", err)
	}
	return &StatusOKOutput{Body: StatusOKResponse{Status: string(ResultOK)}}, nil
}

type SetLocaleInput struct {
	Body struct {
		Locale string `json:"locale" enum:"en,id" doc:"Preferred language locale ('en' or 'id')"`
	}
}

type SetLocaleOutput struct {
	Body struct {
		Locale string `json:"locale"`
	}
}

func (s *Server) handleSetUserLocale(ctx context.Context, input *SetLocaleInput) (*SetLocaleOutput, error) {
	access := accessFromContext(ctx)
	if access == nil {
		return nil, huma.Error401Unauthorized("authentication required")
	}
	locale := strings.ToLower(strings.TrimSpace(input.Body.Locale))
	if model.Locale(locale) != model.LocaleEnglish && model.Locale(locale) != model.LocaleIndonesian {
		return nil, huma.Error400BadRequest("invalid locale: must be 'en' or 'id'")
	}
	if access.identity.AuthDisabled {
		return &SetLocaleOutput{Body: struct {
			Locale string `json:"locale"`
		}{Locale: locale}}, nil
	}
	if s.store == nil {
		return nil, huma.Error503ServiceUnavailable("storage service not available")
	}
	if err := s.store.UpdateUserLocale(ctx, access.identity.Email, locale); err != nil {
		return nil, huma.Error500InternalServerError("failed to update locale", err)
	}
	return &SetLocaleOutput{Body: struct {
		Locale string `json:"locale"`
	}{Locale: locale}}, nil
}
