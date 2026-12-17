// Package worker provides background scheduled synchronization
// of warehouse order data from remote sources (Google Sheets or CSV) into local storage.
package worker

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/awang-karisma/warehouse-parser/pkg/model"
	"github.com/awang-karisma/warehouse-parser/pkg/normalizer"
	"github.com/awang-karisma/warehouse-parser/pkg/parser"
	"github.com/awang-karisma/warehouse-parser/pkg/storage"
	"github.com/awang-karisma/warehouse-parser/pkg/telemetry"
	"go.opentelemetry.io/otel/attribute"
	otellog "go.opentelemetry.io/otel/log"
	"google.golang.org/api/sheets/v4"
)

// Config holds the configuration for the sync worker.
type Config struct {
	Interval                   time.Duration  `json:"interval"`
	WorkHoursStart             string         `json:"work_hours_start"` // "08:00", HH:MM 24h format
	WorkHoursEnd               string         `json:"work_hours_end"`   // "17:00", HH:MM 24h format
	Timezone                   string         `json:"timezone"`         // e.g. "Asia/Makassar", default UTC+8
	WorkDays                   []time.Weekday `json:"work_days"`        // e.g. Mon-Sat
	SpreadsheetID              string         `json:"spreadsheet_id"`
	SheetName                  string         `json:"sheet_name"`
	POSheetName                string         `json:"po_sheet_name"`
	CSVFallbackPath            string         `json:"csv_fallback_path"`
	BypassWorkHoursOnFirstSync *bool          `json:"bypass_work_hours_on_first_sync"`
}

// Fetcher defines the interface for retrieving order items and orders from remote data.
type Fetcher interface {
	Fetch(ctx context.Context, aliases map[string]model.CustomerAlias) ([]model.NormalizedItem, []model.Order, error)
}

// PurchaseOrderFetcher is an optional interface implemented by Fetchers
// that can also retrieve purchase order items from the "PERMINTAAN PEMBELIAN" sheet.
type PurchaseOrderFetcher interface {
	FetchPurchaseOrders(ctx context.Context, aliases map[string]string) ([]model.PurchaseOrderItem, error)
}

// SheetsFetcher fetches both order tracking items and purchase order items from Google Sheets.
type SheetsFetcher struct {
	svc           *sheets.Service
	spreadsheetID string
	sheetName     string
	poSheetName   string
}

// Fetch retrieves normalized order items and grouped orders from the main sheet.
func (f *SheetsFetcher) Fetch(ctx context.Context, aliases map[string]model.CustomerAlias) ([]model.NormalizedItem, []model.Order, error) {
	return parser.ParseSheetWithAliases(ctx, f.svc, f.spreadsheetID, f.sheetName, aliases)
}

// FetchPurchaseOrders retrieves purchase order items from the configured PO sheet.
func (f *SheetsFetcher) FetchPurchaseOrders(ctx context.Context, aliases map[string]string) ([]model.PurchaseOrderItem, error) {
	sheetName := f.poSheetName
	if sheetName == "" {
		sheetName = "PERMINTAAN PEMBELIAN"
	}
	return parser.ParsePurchaseOrderSheet(ctx, f.svc, f.spreadsheetID, sheetName, aliases)
}

// WithPOSheetName sets the purchase order sheet name on the SheetsFetcher.
func (f *SheetsFetcher) WithPOSheetName(poSheetName string) *SheetsFetcher {
	f.poSheetName = poSheetName
	return f
}

// WorkbookFetcher serves order and purchase order items from one downloaded Excel workbook,
// so both fetches of a sync run read the same file version.
type WorkbookFetcher struct {
	workbook               *parser.Workbook
	sheetName, poSheetName string
}

// NewWorkbookFetcher creates a Fetcher over an already downloaded workbook.
func NewWorkbookFetcher(workbook *parser.Workbook, sheetName, poSheetName string) *WorkbookFetcher {
	return &WorkbookFetcher{workbook: workbook, sheetName: sheetName, poSheetName: poSheetName}
}

// Fetch normalizes the workbook's order tab.
func (f *WorkbookFetcher) Fetch(ctx context.Context, aliases map[string]model.CustomerAlias) ([]model.NormalizedItem, []model.Order, error) {
	return parser.ParseWorkbookOrders(f.workbook, f.sheetName, aliases)
}

// FetchPurchaseOrders normalizes the workbook's purchase order tab.
func (f *WorkbookFetcher) FetchPurchaseOrders(ctx context.Context, aliases map[string]string) ([]model.PurchaseOrderItem, error) {
	return parser.ParseWorkbookPurchaseOrders(f.workbook, f.poSheetName, aliases)
}

// FetcherFunc is an adapter to allow the use of ordinary functions as Fetchers.
type FetcherFunc func(ctx context.Context, aliases map[string]model.CustomerAlias) ([]model.NormalizedItem, []model.Order, error)

// Fetch calls f(ctx, aliases).
func (f FetcherFunc) Fetch(ctx context.Context, aliases map[string]model.CustomerAlias) ([]model.NormalizedItem, []model.Order, error) {
	return f(ctx, aliases)
}

// NewSheetsFetcher creates a Fetcher backed by the Google Sheets service.
func NewSheetsFetcher(svc *sheets.Service, spreadsheetID, sheetName string) *SheetsFetcher {
	return &SheetsFetcher{
		svc:           svc,
		spreadsheetID: spreadsheetID,
		sheetName:     sheetName,
		poSheetName:   "PERMINTAAN PEMBELIAN",
	}
}

// NewCSVFetcher creates a Fetcher backed by a local CSV file.
func NewCSVFetcher(filePath string) Fetcher {
	return FetcherFunc(func(ctx context.Context, aliases map[string]model.CustomerAlias) ([]model.NormalizedItem, []model.Order, error) {
		return parser.ParseCSVFileWithAliases(filePath, aliases)
	})
}

// Status represents the operational status of the Worker.
type Status struct {
	LastRunTime       time.Time     `json:"last_run_time"`
	NextRunTime       time.Time     `json:"next_run_time"`
	LastDuration      time.Duration `json:"last_duration"`
	IsInsideWorkHours bool          `json:"is_inside_work_hours"`
	Status            string        `json:"status"` // "IDLE", "SYNCING", "OUTSIDE_HOURS", "ERROR"
	LastError         string        `json:"last_error,omitempty"`
}

// SyncEvent represents a progress or completion event during synchronization.
type SyncEvent struct {
	Status     string              `json:"status"` // "SYNCING", "SUCCESS", "ERROR"
	Message    string              `json:"message,omitempty"`
	Record     *storage.SyncRecord `json:"record,omitempty"`
	DurationMs int64               `json:"duration_ms,omitempty"`
	Error      string              `json:"error,omitempty"`
}

// Worker coordinates periodic synchronization within allowed work hours.
type Worker struct {
	cfg                        Config
	store                      *storage.Storage
	source                     func(context.Context) (Fetcher, error)
	immediate                  chan struct{}
	loc                        *time.Location
	startMin                   int // minutes from midnight (0..1439)
	endMin                     int // minutes from midnight (0..1439)
	bypassWorkHoursOnFirstSync bool
	syncMu                     sync.Mutex

	mu           sync.RWMutex
	lastRunTime  time.Time
	lastDuration time.Duration
	status       string
	lastError    string

	subMu       sync.Mutex
	subscribers map[chan SyncEvent]struct{}
}

// New creates and initializes a new Worker.
func New(cfg Config, store *storage.Storage, fetcher Fetcher) (*Worker, error) {
	if store == nil {
		return nil, errors.New("storage cannot be nil")
	}

	if fetcher == nil {
		if cfg.CSVFallbackPath != "" {
			fetcher = NewCSVFetcher(cfg.CSVFallbackPath)
		} else {
			return nil, errors.New("fetcher or CSVFallbackPath must be provided")
		}
	}
	return NewWithFetcherSource(cfg, store, func(context.Context) (Fetcher, error) { return fetcher, nil })
}

// NewWithFetcherSource resolves the source once for each sync run.
func NewWithFetcherSource(cfg Config, store *storage.Storage, source func(context.Context) (Fetcher, error)) (*Worker, error) {
	if store == nil {
		return nil, errors.New("storage cannot be nil")
	}
	if source == nil {
		return nil, errors.New("fetcher source cannot be nil")
	}

	// Apply configuration defaults
	if cfg.Interval <= 0 {
		cfg.Interval = 15 * time.Minute
	}
	if cfg.WorkHoursStart == "" {
		cfg.WorkHoursStart = "08:00"
	}
	if cfg.WorkHoursEnd == "" {
		cfg.WorkHoursEnd = "17:00"
	}
	if cfg.Timezone == "" {
		cfg.Timezone = "Asia/Makassar"
	}
	if len(cfg.WorkDays) == 0 {
		cfg.WorkDays = []time.Weekday{
			time.Monday,
			time.Tuesday,
			time.Wednesday,
			time.Thursday,
			time.Friday,
			time.Saturday,
		}
	}

	loc, err := ParseTimezone(cfg.Timezone)
	if err != nil {
		return nil, fmt.Errorf("failed to parse timezone: %w", err)
	}

	startMin, err := parseTimeOfDay(cfg.WorkHoursStart)
	if err != nil {
		return nil, fmt.Errorf("invalid WorkHoursStart: %w", err)
	}

	endMin, err := parseTimeOfDay(cfg.WorkHoursEnd)
	if err != nil {
		return nil, fmt.Errorf("invalid WorkHoursEnd: %w", err)
	}

	bypassOnFirst := true
	if cfg.BypassWorkHoursOnFirstSync != nil {
		bypassOnFirst = *cfg.BypassWorkHoursOnFirstSync
	}

	w := &Worker{
		cfg:                        cfg,
		store:                      store,
		source:                     source,
		immediate:                  make(chan struct{}, 1),
		loc:                        loc,
		startMin:                   startMin,
		endMin:                     endMin,
		bypassWorkHoursOnFirstSync: bypassOnFirst,
		status:                     string(model.WorkerIdle),
		subscribers:                make(map[chan SyncEvent]struct{}),
	}
	return w, nil
}

// parseTimeOfDay parses HH:MM 24-hour format into minutes from midnight (0..1439).
func parseTimeOfDay(s string) (int, error) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 2 {
		return 0, fmt.Errorf("expected format HH:MM, got %q", s)
	}
	hour, err := strconv.Atoi(parts[0])
	if err != nil || hour < 0 || hour > 23 {
		return 0, fmt.Errorf("invalid hour %q in %q", parts[0], s)
	}
	min, err := strconv.Atoi(parts[1])
	if err != nil || min < 0 || min > 59 {
		return 0, fmt.Errorf("invalid minute %q in %q", parts[1], s)
	}
	return hour*60 + min, nil
}

// ParseTimezone loads or creates a Location for the given timezone identifier.
func ParseTimezone(tz string) (*time.Location, error) {
	clean := strings.TrimSpace(tz)
	switch strings.ToUpper(clean) {
	case "UTC+8", "GMT+8", "+08:00":
		return time.FixedZone("UTC+8", 8*3600), nil
	case "UTC+7", "GMT+7", "+07:00":
		return time.FixedZone("UTC+7", 7*3600), nil
	case "UTC+9", "GMT+9", "+09:00":
		return time.FixedZone("UTC+9", 9*3600), nil
	case "UTC", "GMT":
		return time.UTC, nil
	}

	loc, err := time.LoadLocation(clean)
	if err != nil {
		// Fallback for Asia/Makassar if zoneinfo is absent on host
		if clean == "Asia/Makassar" {
			return time.FixedZone("Asia/Makassar", 8*3600), nil
		}
		return nil, err
	}
	return loc, nil
}

// IsWithinWorkHours checks whether t falls within configured WorkDays and
// the half-open interval [WorkHoursStart, WorkHoursEnd) in the configured timezone.
func (w *Worker) IsWithinWorkHours(t time.Time) bool {
	tInLoc := t.In(w.loc)

	// Check weekday
	weekdayOK := false
	for _, wd := range w.cfg.WorkDays {
		if tInLoc.Weekday() == wd {
			weekdayOK = true
			break
		}
	}
	if !weekdayOK {
		return false
	}

	// Check minutes from midnight
	curMin := tInLoc.Hour()*60 + tInLoc.Minute()
	if w.startMin <= w.endMin {
		return curMin >= w.startMin && curMin < w.endMin
	}
	// Overnight interval (e.g. 22:00 to 06:00)
	return curMin >= w.startMin || curMin < w.endMin
}

// Subscribe registers a new subscriber channel for sync events.
func (w *Worker) Subscribe() <-chan SyncEvent {
	w.subMu.Lock()
	defer w.subMu.Unlock()
	ch := make(chan SyncEvent, 16)
	w.subscribers[ch] = struct{}{}
	return ch
}

// Unsubscribe removes a subscriber channel and closes it.
func (w *Worker) Unsubscribe(ch <-chan SyncEvent) {
	w.subMu.Lock()
	defer w.subMu.Unlock()
	for c := range w.subscribers {
		if c == ch {
			delete(w.subscribers, c)
			close(c)
			break
		}
	}
}

// broadcast sends an event to all active subscribers without blocking.
func (w *Worker) broadcast(evt SyncEvent) {
	w.subMu.Lock()
	defer w.subMu.Unlock()
	for ch := range w.subscribers {
		select {
		case ch <- evt:
		default:
			// subscriber is slow or stale, drop
		}
	}
}

// RunOnce performs a single synchronization run.
// If outside work hours and force is false, it logs and skips.
// If inside work hours or force is true, it calls fetcher and SyncMirror.
func (w *Worker) RunOnce(ctx context.Context, force bool) error {
	w.syncMu.Lock()
	defer w.syncMu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}
	now := time.Now().In(w.loc)
	inHours := w.IsWithinWorkHours(now)

	isFirstSync := false
	if w.bypassWorkHoursOnFirstSync {
		hasSynced, err := w.store.HasSynced(ctx)
		if err != nil {
			lastRec, _ := w.store.GetLastSync(ctx)
			hasSynced = lastRec != nil && model.SyncStatus(lastRec.Status) == model.SyncSuccess
		}
		isFirstSync = !hasSynced
	}

	if !inHours && !force && !isFirstSync {
		log.Println("Outside working hours, skipping scheduled sync")
		w.mu.Lock()
		w.lastRunTime = now
		w.status = string(model.WorkerOutsideHours)
		w.mu.Unlock()
		return nil
	}

	if !inHours && !force && isFirstSync {
		log.Println("First-time sync detected (no prior successful sync in database): bypassing working hours check to populate initial data")
	}

	trigger := "scheduled"
	if force {
		trigger = "manual"
	} else if isFirstSync {
		trigger = "initial"
	}

	w.mu.Lock()
	w.status = string(model.WorkerSyncing)
	w.mu.Unlock()
	w.broadcast(SyncEvent{Status: string(model.Syncing), Message: "fetching data from source"})

	startTime := time.Now()
	aliases, err := w.store.GetCustomerAliases(ctx)
	if err != nil {
		duration := time.Since(startTime)
		w.mu.Lock()
		w.lastRunTime = startTime
		w.lastDuration = duration
		w.status = string(model.WorkerError)
		w.lastError = err.Error()
		w.mu.Unlock()

		_ = w.store.RecordSync(ctx, string(model.SyncError), 0, 0, fmt.Sprintf("failed to load customer aliases: %v", err), duration.Milliseconds())
		w.broadcast(SyncEvent{Status: string(model.SyncError), Error: fmt.Sprintf("failed to load customer aliases: %v", err), DurationMs: duration.Milliseconds()})
		emitSyncFailure(ctx, "load_customer_aliases", trigger, duration, 0, 0, err)
		return fmt.Errorf("failed to load customer aliases: %w", err)
	}

	policies, err := w.store.GetWorkdayPolicies(ctx)
	if err != nil {
		duration := time.Since(startTime)
		w.mu.Lock()
		w.lastRunTime = startTime
		w.lastDuration = duration
		w.status = string(model.WorkerError)
		w.lastError = err.Error()
		w.mu.Unlock()

		_ = w.store.RecordSync(ctx, string(model.SyncError), 0, 0, fmt.Sprintf("failed to load workday policies: %v", err), duration.Milliseconds())
		w.broadcast(SyncEvent{Status: string(model.SyncError), Error: fmt.Sprintf("failed to load workday policies: %v", err), DurationMs: duration.Milliseconds()})
		emitSyncFailure(ctx, "load_workday_policies", trigger, duration, 0, 0, err)
		return fmt.Errorf("failed to load workday policies: %w", err)
	}

	fetcher, err := w.source(ctx)
	if err == nil && fetcher == nil {
		err = errors.New("fetcher source returned nil")
	}
	var items []model.NormalizedItem
	var orders []model.Order
	if err == nil {
		items, orders, err = fetcher.Fetch(ctx, aliases)
	}
	if err != nil {
		duration := time.Since(startTime)
		w.mu.Lock()
		w.lastRunTime = startTime
		w.lastDuration = duration
		w.status = string(model.WorkerError)
		w.lastError = err.Error()
		w.mu.Unlock()

		_ = w.store.RecordSync(ctx, string(model.SyncError), 0, 0, err.Error(), duration.Milliseconds())
		w.broadcast(SyncEvent{Status: string(model.SyncError), Error: err.Error(), DurationMs: duration.Milliseconds()})
		emitSyncFailure(ctx, "fetch_source", trigger, duration, 0, 0, err)
		return fmt.Errorf("fetch failed: %w", err)
	}

	// Recompute lead time for both flat items and nested order items against full policy history
	for i := range items {
		items[i].LeadTimePengiriman = normalizer.CalculateLeadTime(
			items[i].Tanggal,
			items[i].TanggalPengiriman,
			items[i].Jumlah,
			items[i].JumlahTerkirim,
			items[i].StatusOrder,
			policies,
		)
	}
	for i := range orders {
		for j := range orders[i].Items {
			orders[i].Items[j].LeadTimePengiriman = normalizer.CalculateLeadTime(
				orders[i].Tanggal,
				orders[i].Items[j].TanggalPengiriman,
				orders[i].Items[j].Jumlah,
				orders[i].Items[j].JumlahTerkirim,
				orders[i].Items[j].StatusOrder,
				policies,
			)
		}
	}

	w.broadcast(SyncEvent{Status: string(model.Syncing), Message: "writing to database"})
	err = w.store.SyncMirror(ctx, items, orders)
	if err == nil {
		if poFetcher, ok := fetcher.(PurchaseOrderFetcher); ok {
			poAliases := make(map[string]string, len(aliases))
			for k, v := range aliases {
				poAliases[k] = v.Canonical
			}
			if poItems, poErr := poFetcher.FetchPurchaseOrders(ctx, poAliases); poErr != nil {
				log.Printf("warning: failed to fetch purchase orders: %v", poErr)
				telemetry.Emit(ctx, telemetry.Event{
					Name:     "worker.purchase_orders.failed",
					Severity: otellog.SeverityWarn,
					Body:     fmt.Sprintf("Failed to fetch purchase orders: %v", poErr),
					Err:      poErr,
					Attributes: []attribute.KeyValue{
						attribute.String("sync.stage", "fetch_purchase_orders"),
						attribute.String("sync.trigger", trigger),
						attribute.String("error.message", poErr.Error()),
					},
				})
			} else if syncErr := w.store.SyncPurchaseOrders(ctx, poItems); syncErr != nil {
				log.Printf("warning: failed to sync purchase orders: %v", syncErr)
				telemetry.Emit(ctx, telemetry.Event{
					Name:     "worker.purchase_orders.failed",
					Severity: otellog.SeverityWarn,
					Body:     fmt.Sprintf("Failed to sync purchase orders: %v", syncErr),
					Err:      syncErr,
					Attributes: []attribute.KeyValue{
						attribute.String("sync.stage", "sync_purchase_orders"),
						attribute.String("sync.trigger", trigger),
						attribute.String("error.message", syncErr.Error()),
					},
				})
			}
		}
	}
	duration := time.Since(startTime)

	w.mu.Lock()
	w.lastRunTime = startTime
	w.lastDuration = duration
	if err != nil {
		w.status = string(model.WorkerError)
		w.lastError = err.Error()
		w.mu.Unlock()

		_ = w.store.RecordSync(ctx, string(model.SyncError), len(items), len(orders), err.Error(), duration.Milliseconds())
		w.broadcast(SyncEvent{Status: string(model.SyncError), Error: err.Error(), DurationMs: duration.Milliseconds()})
		emitSyncFailure(ctx, "sync_mirror", trigger, duration, len(items), len(orders), err)
		return fmt.Errorf("sync mirror failed: %w", err)
	}

	_ = w.store.UpdateLastSyncDuration(ctx, duration.Milliseconds())

	w.status = string(model.WorkerIdle)
	w.lastError = ""
	w.mu.Unlock()

	rec, _ := w.store.GetLastSync(ctx)
	w.broadcast(SyncEvent{Status: string(model.SyncSuccess), Record: rec, DurationMs: duration.Milliseconds()})
	log.Printf("Sync completed successfully (%d items, %d orders in %s)", len(items), len(orders), duration.Round(time.Millisecond))
	telemetry.Emit(ctx, telemetry.Event{
		Name:     "worker.sync.completed",
		Severity: otellog.SeverityInfo,
		Body:     fmt.Sprintf("Sync completed (%d items, %d orders in %dms)", len(items), len(orders), duration.Milliseconds()),
		Attributes: []attribute.KeyValue{
			attribute.String("sync.trigger", trigger),
			attribute.Int64("duration_ms", duration.Milliseconds()),
			attribute.Int("items_count", len(items)),
			attribute.Int("orders_count", len(orders)),
		},
	})

	return nil
}

func emitSyncFailure(ctx context.Context, stage, trigger string, duration time.Duration, itemsCount, ordersCount int, err error) {
	telemetry.Emit(ctx, telemetry.Event{
		Name:     "worker.sync.failed",
		Severity: otellog.SeverityError,
		Body:     fmt.Sprintf("Warehouse sync failed at %s: %v", stage, err),
		Err:      err,
		Attributes: []attribute.KeyValue{
			attribute.String("sync.stage", stage),
			attribute.String("sync.trigger", trigger),
			attribute.Int64("duration_ms", duration.Milliseconds()),
			attribute.Int("items_count", itemsCount),
			attribute.Int("orders_count", ordersCount),
			attribute.String("error.message", err.Error()),
		},
	})
}

// RequestImmediateSync queues one forced run without blocking the caller.
func (w *Worker) RequestImmediateSync() {
	select {
	case w.immediate <- struct{}{}:
	default:
	}
}

// Start runs the worker sync loop with a ticker at cfg.Interval until ctx is cancelled.
func (w *Worker) Start(ctx context.Context) {
	ticker := time.NewTicker(w.cfg.Interval)
	defer ticker.Stop()

	// Initial run in background
	if err := w.RunOnce(ctx, false); err != nil {
		log.Printf("warning: initial background sync error: %v", err)
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-w.immediate:
			if err := w.RunOnce(ctx, true); err != nil {
				log.Printf("warning: immediate sync error: %v", err)
			}
		case <-ticker.C:
			if err := w.RunOnce(ctx, false); err != nil {
				log.Printf("warning: scheduled sync error: %v", err)
			}
		}
	}
}

// Status returns current snapshot metrics of the worker.
func (w *Worker) Status() Status {
	w.mu.RLock()
	defer w.mu.RUnlock()

	now := time.Now().In(w.loc)
	inHours := w.IsWithinWorkHours(now)

	var nextRun time.Time
	if !w.lastRunTime.IsZero() {
		nextRun = w.lastRunTime.Add(w.cfg.Interval)
	} else {
		nextRun = now.Add(w.cfg.Interval)
	}

	return Status{
		LastRunTime:       w.lastRunTime,
		NextRunTime:       nextRun,
		LastDuration:      w.lastDuration,
		IsInsideWorkHours: inHours,
		Status:            w.status,
		LastError:         w.lastError,
	}
}
