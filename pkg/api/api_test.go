package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/awang-karisma/warehouse-parser/internal/teststorage"
	"github.com/awang-karisma/warehouse-parser/pkg/api"
	"github.com/awang-karisma/warehouse-parser/pkg/auth"
	"github.com/awang-karisma/warehouse-parser/pkg/config"
	"github.com/awang-karisma/warehouse-parser/pkg/model"
	"github.com/awang-karisma/warehouse-parser/pkg/storage"
	"github.com/awang-karisma/warehouse-parser/pkg/version"
	"github.com/awang-karisma/warehouse-parser/pkg/worker"
	"github.com/gofiber/fiber/v3"
)

func setupTestServer(t *testing.T, customConfig ...*config.Config) (*api.Server, *storage.Storage, *worker.Worker) {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "test_api.db")
	store, err := teststorage.OpenSQLite(t, dbPath)
	if err != nil {
		t.Fatalf("failed to create test storage: %v", err)
	}
	t.Cleanup(func() {
		_ = store.Close()
	})

	sampleItems := []model.NormalizedItem{
		{
			RowIndex:           2,
			Tanggal:            model.ParseDate("02/01/2026"),
			Customer:           "RS Narmada",
			Area:               "Lombok Barat",
			NamaBarang:         "Yellowtip",
			Jumlah:             "6",
			Satuan:             "SAK",
			TanggalPengiriman:  "07/01/2026",
			LeadTimePengiriman: "5",
			JumlahTerkirim:     "6",
			BelumTerkirim:      "0",
			StatusOrder:        "SELESAI",
			StatusBarang:       "DONE",
		},
		{
			RowIndex:           3,
			OrderNumber:        "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2",
			EcatalogNumber:     "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2",
			Tanggal:            model.ParseDate("02/01/2026"),
			Customer:           "RS Patuh Karya",
			Area:               "Lombok Tengah",
			NamaBarang:         "BC-5D Control",
			Jumlah:             "1",
			Satuan:             "SET",
			TanggalPengiriman:  "14/01/2026",
			LeadTimePengiriman: "5",
			JumlahTerkirim:     "1",
			BelumTerkirim:      "0",
			StatusOrder:        "SELESAI",
			StatusBarang:       "DONE",
		},
	}

	sampleOrders := []model.Order{
		{
			ID:       "ORD-0001",
			Tanggal:  model.ParseDate("02/01/2026"),
			Customer: "RS Narmada",
			Area:     "Lombok Barat",
			Items: []model.OrderItem{
				{
					RowIndex:           2,
					NamaBarang:         "Yellowtip",
					Jumlah:             "6",
					Satuan:             "SAK",
					TanggalPengiriman:  "07/01/2026",
					LeadTimePengiriman: "5",
					JumlahTerkirim:     "6",
					BelumTerkirim:      "0",
					StatusOrder:        "SELESAI",
					StatusBarang:       "DONE",
				},
			},
		},
		{
			ID:             "ORD-0002",
			OrderNumber:    "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2",
			EcatalogNumber: "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2",
			Tanggal:        model.ParseDate("02/01/2026"),
			Customer:       "RS Patuh Karya",
			Area:           "Lombok Tengah",
			Items: []model.OrderItem{
				{
					RowIndex:           3,
					OrderNumber:        "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2",
					EcatalogNumber:     "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2",
					NamaBarang:         "BC-5D Control",
					Jumlah:             "1",
					Satuan:             "SET",
					TanggalPengiriman:  "14/01/2026",
					LeadTimePengiriman: "5",
					JumlahTerkirim:     "1",
					BelumTerkirim:      "0",
					StatusOrder:        "SELESAI",
					StatusBarang:       "DONE",
				},
			},
		},
	}

	// Populate initial data
	if err := store.SyncMirror(context.Background(), sampleItems, sampleOrders); err != nil {
		t.Fatalf("failed to populate test storage: %v", err)
	}

	fetcher := worker.FetcherFunc(func(ctx context.Context, aliases map[string]model.CustomerAlias) ([]model.NormalizedItem, []model.Order, error) {
		return sampleItems, sampleOrders, nil
	})

	w, err := worker.New(worker.Config{
		Interval:       15 * time.Minute,
		WorkHoursStart: "00:00",
		WorkHoursEnd:   "23:59",
		Timezone:       "Asia/Makassar",
	}, store, fetcher)
	if err != nil {
		t.Fatalf("failed to initialize worker: %v", err)
	}

	var appCfg *config.Config
	if len(customConfig) > 0 && customConfig[0] != nil {
		appCfg = customConfig[0]
	}
	srv := api.New(api.Config{
		Store:     store,
		Worker:    w,
		AppConfig: appCfg,
	})

	return srv, store, w
}

func TestHealthEndpoint(t *testing.T) {
	srv, _, _ := setupTestServer(t)

	req, _ := http.NewRequest("GET", "/health", nil)
	resp, err := srv.App().Test(req)
	if err != nil {
		t.Fatalf("failed to execute request: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected status 200, got %d", resp.StatusCode)
	}

	var body map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("failed to decode json body: %v", err)
	}

	if body["status"] != "ok" {
		t.Errorf("expected status=ok, got %v", body["status"])
	}
}

func TestStatusEndpoint(t *testing.T) {
	srv, _, _ := setupTestServer(t)

	req, _ := http.NewRequest("GET", "/api/v1/status", nil)
	resp, err := srv.App().Test(req)
	if err != nil {
		t.Fatalf("failed to execute request: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected status 200, got %d", resp.StatusCode)
	}

	var statusResp api.StatusResponse
	if err := json.NewDecoder(resp.Body).Decode(&statusResp); err != nil {
		t.Fatalf("failed to decode status response: %v", err)
	}

	if statusResp.Status == "" {
		t.Errorf("expected non-empty status")
	}
	if statusResp.LastRecord == nil {
		t.Errorf("expected non-nil last sync record")
	}
}

func TestSyncEndpoint(t *testing.T) {
	srv, _, _ := setupTestServer(t)

	req, _ := http.NewRequest("POST", "/api/v1/sync", nil)
	resp, err := srv.App().Test(req)
	if err != nil {
		t.Fatalf("failed to execute request: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected status 200, got %d", resp.StatusCode)
	}

	var syncResp api.SyncResponse
	if err := json.NewDecoder(resp.Body).Decode(&syncResp); err != nil {
		t.Fatalf("failed to decode sync response: %v", err)
	}

	if syncResp.Status != "ok" {
		t.Errorf("expected status=ok, got %s", syncResp.Status)
	}
	if syncResp.Record == nil {
		t.Errorf("expected non-nil record")
	}
}

func TestOrdersEndpoints(t *testing.T) {
	srv, _, _ := setupTestServer(t)

	t.Run("list orders all", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/orders", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("failed to execute request: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected status 200, got %d", resp.StatusCode)
		}

		var ordersResp api.OrdersResponse
		if err := json.NewDecoder(resp.Body).Decode(&ordersResp); err != nil {
			t.Fatalf("failed to decode orders response: %v", err)
		}

		if ordersResp.Total != 2 {
			t.Errorf("expected Total=2, got %d", ordersResp.Total)
		}
		if len(ordersResp.Orders) != 2 {
			t.Errorf("expected 2 orders, got %d", len(ordersResp.Orders))
		}
	})

	t.Run("filter orders by customer", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/orders?customer=Narmada", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("failed to execute request: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected status 200, got %d", resp.StatusCode)
		}

		var ordersResp api.OrdersResponse
		if err := json.NewDecoder(resp.Body).Decode(&ordersResp); err != nil {
			t.Fatalf("failed to decode orders response: %v", err)
		}

		if ordersResp.Total != 1 {
			t.Errorf("expected Total=1, got %d", ordersResp.Total)
		}
		if ordersResp.Orders[0].Customer != "RS Narmada" {
			t.Errorf("expected customer RS Narmada, got %s", ordersResp.Orders[0].Customer)
		}
	})

	t.Run("filter orders by order_number", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/orders?order_number=EP-01KPSBM6ANVBV1MMJ2G8QYDDD2", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("failed to execute request: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected status 200, got %d", resp.StatusCode)
		}

		var ordersResp api.OrdersResponse
		if err := json.NewDecoder(resp.Body).Decode(&ordersResp); err != nil {
			t.Fatalf("failed to decode orders response: %v", err)
		}

		if ordersResp.Total != 1 {
			t.Fatalf("expected Total=1, got %d", ordersResp.Total)
		}
		if ordersResp.Orders[0].ID != "ORD-0002" {
			t.Errorf("expected ORD-0002, got %s", ordersResp.Orders[0].ID)
		}
		if ordersResp.Orders[0].OrderNumber != "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2" {
			t.Errorf("expected order_number EP-01KPSBM6ANVBV1MMJ2G8QYDDD2, got %s", ordersResp.Orders[0].OrderNumber)
		}
		if ordersResp.Orders[0].EcatalogNumber != "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2" {
			t.Errorf("expected ecatalog_number EP-01KPSBM6ANVBV1MMJ2G8QYDDD2, got %s", ordersResp.Orders[0].EcatalogNumber)
		}
	})

	t.Run("filter orders by ecatalog_number", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/orders?ecatalog_number=EP-01KPSBM6ANVBV1MMJ2G8QYDDD2", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("failed to execute request: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected status 200, got %d", resp.StatusCode)
		}

		var ordersResp api.OrdersResponse
		if err := json.NewDecoder(resp.Body).Decode(&ordersResp); err != nil {
			t.Fatalf("failed to decode orders response: %v", err)
		}

		if ordersResp.Total != 1 {
			t.Fatalf("expected Total=1, got %d", ordersResp.Total)
		}
		if ordersResp.Orders[0].ID != "ORD-0002" {
			t.Errorf("expected ORD-0002, got %s", ordersResp.Orders[0].ID)
		}
	})

	t.Run("get order by ID found", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/orders/ORD-0001", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("failed to execute request: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected status 200, got %d", resp.StatusCode)
		}

		var ord model.Order
		if err := json.NewDecoder(resp.Body).Decode(&ord); err != nil {
			t.Fatalf("failed to decode order: %v", err)
		}

		if ord.ID != "ORD-0001" {
			t.Errorf("expected ID ORD-0001, got %s", ord.ID)
		}
		if len(ord.Items) != 1 {
			t.Errorf("expected 1 line item, got %d", len(ord.Items))
		}
		if ord.Items[0].NamaBarang != "Yellowtip" {
			t.Errorf("expected item Yellowtip, got %s", ord.Items[0].NamaBarang)
		}
	})

	t.Run("get order by ID not found", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/orders/ORD-9999", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("failed to execute request: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("expected status 404, got %d", resp.StatusCode)
		}
	})
}

func TestItemsEndpoint(t *testing.T) {
	srv, _, _ := setupTestServer(t)

	t.Run("list all items", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/items", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("failed to execute request: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected status 200, got %d", resp.StatusCode)
		}

		var itemsResp api.ItemsResponse
		if err := json.NewDecoder(resp.Body).Decode(&itemsResp); err != nil {
			t.Fatalf("failed to decode items response: %v", err)
		}

		if itemsResp.Total != 2 {
			t.Errorf("expected Total=2, got %d", itemsResp.Total)
		}
		if len(itemsResp.Items) != 2 {
			t.Errorf("expected 2 items, got %d", len(itemsResp.Items))
		}
	})

	t.Run("filter items by nama_barang", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/items?nama_barang=Yellowtip", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("failed to execute request: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected status 200, got %d", resp.StatusCode)
		}

		var itemsResp api.ItemsResponse
		if err := json.NewDecoder(resp.Body).Decode(&itemsResp); err != nil {
			t.Fatalf("failed to decode items response: %v", err)
		}

		if itemsResp.Total != 1 {
			t.Errorf("expected Total=1, got %d", itemsResp.Total)
		}
		if itemsResp.Items[0].NamaBarang != "Yellowtip" {
			t.Errorf("expected NamaBarang Yellowtip, got %s", itemsResp.Items[0].NamaBarang)
		}
	})

	t.Run("filter items by order_number", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/items?order_number=EP-01KPSBM6ANVBV1MMJ2G8QYDDD2", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("failed to execute request: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected status 200, got %d", resp.StatusCode)
		}

		var itemsResp api.ItemsResponse
		if err := json.NewDecoder(resp.Body).Decode(&itemsResp); err != nil {
			t.Fatalf("failed to decode items response: %v", err)
		}

		if itemsResp.Total != 1 {
			t.Fatalf("expected Total=1, got %d", itemsResp.Total)
		}
		if itemsResp.Items[0].NamaBarang != "BC-5D Control" {
			t.Errorf("expected NamaBarang BC-5D Control, got %s", itemsResp.Items[0].NamaBarang)
		}
		if itemsResp.Items[0].OrderNumber != "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2" {
			t.Errorf("expected OrderNumber EP-01KPSBM6ANVBV1MMJ2G8QYDDD2, got %s", itemsResp.Items[0].OrderNumber)
		}
		if itemsResp.Items[0].EcatalogNumber != "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2" {
			t.Errorf("expected EcatalogNumber EP-01KPSBM6ANVBV1MMJ2G8QYDDD2, got %s", itemsResp.Items[0].EcatalogNumber)
		}
	})

	t.Run("filter items by ecatalog_number", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/items?ecatalog_number=EP-01KPSBM6ANVBV1MMJ2G8QYDDD2", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("failed to execute request: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected status 200, got %d", resp.StatusCode)
		}

		var itemsResp api.ItemsResponse
		if err := json.NewDecoder(resp.Body).Decode(&itemsResp); err != nil {
			t.Fatalf("failed to decode items response: %v", err)
		}

		if itemsResp.Total != 1 {
			t.Fatalf("expected Total=1, got %d", itemsResp.Total)
		}
		if itemsResp.Items[0].NamaBarang != "BC-5D Control" {
			t.Errorf("expected NamaBarang BC-5D Control, got %s", itemsResp.Items[0].NamaBarang)
		}
	})
}

func TestStatsEndpoint(t *testing.T) {
	srv, _, _ := setupTestServer(t)

	req, _ := http.NewRequest("GET", "/api/v1/stats", nil)
	resp, err := srv.App().Test(req)
	if err != nil {
		t.Fatalf("failed to execute request: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200, got %d", resp.StatusCode)
	}

	var stats storage.Stats
	if err := json.NewDecoder(resp.Body).Decode(&stats); err != nil {
		t.Fatalf("failed to decode stats: %v", err)
	}

	if stats.TotalOrders != 2 {
		t.Errorf("expected TotalOrders=2, got %d", stats.TotalOrders)
	}
	if stats.TotalItems != 2 {
		t.Errorf("expected TotalItems=2, got %d", stats.TotalItems)
	}
	if stats.UniqueCustomers != 2 {
		t.Errorf("expected UniqueCustomers=2, got %d", stats.UniqueCustomers)
	}
	if stats.UniqueAreas != 2 {
		t.Errorf("expected UniqueAreas=2, got %d", stats.UniqueAreas)
	}
}

func TestDocumentationRoutes(t *testing.T) {
	srv, _, _ := setupTestServer(t)

	t.Run("openapi json doc", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/openapi.json", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("failed to execute request: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected status 200, got %d", resp.StatusCode)
		}

		ct := resp.Header.Get("Content-Type")
		if !strings.Contains(ct, "application/json") && !strings.Contains(ct, "application/vnd.oai.openapi+json") && !strings.Contains(ct, "application/openapi+json") {
			t.Errorf("expected application/json or application/vnd.oai.openapi+json Content-Type, got %s", ct)
		}

		bodyBytes, _ := io.ReadAll(resp.Body)
		if !strings.Contains(string(bodyBytes), "Warehouse Order Tracking API") {
			t.Errorf("expected openapi json to mention API title, got: %s", string(bodyBytes))
		}
	})

	t.Run("scalar docs html", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/docs", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("failed to execute request: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected status 200, got %d", resp.StatusCode)
		}

		ct := resp.Header.Get("Content-Type")
		if !strings.Contains(ct, "text/html") {
			t.Errorf("expected text/html Content-Type, got %s", ct)
		}
	})
}

func TestNewEndpoints(t *testing.T) {
	srv, _, _ := setupTestServer(t)

	t.Run("GET /api/v1/sync/history", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/sync/history?limit=5", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var data struct {
			Total   int   `json:"total"`
			Records []any `json:"records"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&data)
		if data.Total < 1 {
			t.Errorf("expected at least 1 sync history record, got %d", data.Total)
		}
	})

	t.Run("GET /api/v1/customers", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/customers?limit=10", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var data struct {
			Total     int `json:"total"`
			Customers []struct {
				Name string `json:"name"`
				Area string `json:"area"`
			} `json:"customers"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&data)
		if data.Total != 2 {
			t.Errorf("expected 2 customers, got %d", data.Total)
		}
	})

	t.Run("GET /api/v1/areas", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/areas", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var data struct {
			Total int `json:"total"`
			Areas []struct {
				Name string `json:"name"`
			} `json:"areas"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&data)
		if data.Total != 2 {
			t.Errorf("expected 2 areas, got %d", data.Total)
		}
	})

	t.Run("GET /api/v1/search", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/search?q=Yellowtip", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var data struct {
			Query string `json:"query"`
			Items struct {
				Total int `json:"total"`
			} `json:"items"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&data)
		if data.Items.Total < 1 {
			t.Errorf("expected at least 1 item matching Yellowtip, got %d", data.Items.Total)
		}
	})

	t.Run("GET /api/v1/config", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/config", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var data struct {
			SyncInterval string   `json:"sync_interval"`
			WorkDays     []string `json:"work_days"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&data)
		if len(data.WorkDays) == 0 {
			t.Errorf("expected non-empty work days")
		}
	})

	t.Run("GET /api/v1/system", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/system", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var data struct {
			Version  string `json:"version"`
			Port     string `json:"port"`
			DBDriver string `json:"db_driver"`
			Database struct {
				Driver        string            `json:"driver"`
				Engine        string            `json:"engine"`
				Connected     bool              `json:"connected"`
				SchemaVersion int64             `json:"schema_version"`
				Stats         map[string]string `json:"stats"`
			} `json:"database"`
			Tables map[string]struct {
				RowCount int `json:"row_count"`
			} `json:"tables"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&data)
		if data.Version != version.Version {
			t.Errorf("expected version %s, got %s", version.Version, data.Version)
		}
		if data.DBDriver != "sqlite" || data.Database.Driver != "sqlite" || !data.Database.Connected || data.Database.SchemaVersion != 2 || data.Database.Stats["journal_mode"] == "" {
			t.Errorf("unexpected database status: %+v", data.Database)
		}
		if data.Tables["orders"].RowCount != 2 {
			t.Errorf("expected 2 orders in tables, got %d", data.Tables["orders"].RowCount)
		}
	})

	t.Run("GET /api/v1/orders with status filter", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/orders?status=SELESAI", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var data struct {
			Total int `json:"total"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&data)
		if data.Total != 2 {
			t.Errorf("expected 2 orders with SELESAI, got %d", data.Total)
		}
	})

	t.Run("GET /api/v1/orders with status=BATAL filter", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/orders?status=BATAL", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var data struct {
			Total int `json:"total"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&data)
		if data.Total != 0 {
			t.Errorf("expected 0 orders with BATAL, got %d", data.Total)
		}
	})

	t.Run("GET /api/v1/items/export CSV", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/items/export?format=csv", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		ct := resp.Header.Get("Content-Type")
		if !strings.Contains(ct, "text/csv") {
			t.Errorf("expected text/csv Content-Type, got %s", ct)
		}
		body, _ := io.ReadAll(resp.Body)
		lines := strings.Split(strings.TrimSpace(string(body)), "\n")
		if len(lines) < 3 {
			t.Errorf("expected at least 3 lines (1 header + 2 items), got %d", len(lines))
		}
		if !strings.Contains(lines[0], "Nama Barang") {
			t.Errorf("expected header to contain 'Nama Barang', got %s", lines[0])
		}
	})

	t.Run("GET /api/v1/sync/events", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, "GET", "/api/v1/sync/events", nil)
		resp, err := srv.App().Test(req, fiber.TestConfig{Timeout: 500 * time.Millisecond})
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		ct := resp.Header.Get("Content-Type")
		if !strings.Contains(ct, "text/event-stream") {
			t.Errorf("expected text/event-stream Content-Type, got %s", ct)
		}
	})
}

func TestSetupStaticFiles(t *testing.T) {
	srv, _, _ := setupTestServer(t)

	tempDist := t.TempDir()
	indexFile := filepath.Join(tempDist, "index.html")
	_ = os.WriteFile(indexFile, []byte("<html><body>SolidJS App</body></html>"), 0644)

	assetsDir := filepath.Join(tempDist, "assets")
	_ = os.MkdirAll(assetsDir, 0755)
	jsFile := filepath.Join(assetsDir, "bundle.js")
	_ = os.WriteFile(jsFile, []byte("console.log('bundle');"), 0644)

	srv.SetupStaticFiles(tempDist)

	t.Run("GET / serves index.html", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		body, _ := io.ReadAll(resp.Body)
		if !strings.Contains(string(body), "SolidJS App") {
			t.Errorf("expected index.html content, got %s", string(body))
		}
	})

	t.Run("GET /orders/ORD-0001 SPA fallback serves index.html", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/orders/ORD-0001", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		body, _ := io.ReadAll(resp.Body)
		if !strings.Contains(string(body), "SolidJS App") {
			t.Errorf("expected index.html content, got %s", string(body))
		}
	})

	t.Run("GET /assets/bundle.js serves asset file", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/assets/bundle.js", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		body, _ := io.ReadAll(resp.Body)
		if !strings.Contains(string(body), "bundle") {
			t.Errorf("expected bundle content, got %s", string(body))
		}
	})
}

func TestCustomerAliasesAPI(t *testing.T) {
	srv, store, _ := setupTestServer(t)

	// 1. Initially empty groups
	t.Run("GET /api/v1/customer-aliases initially empty", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/customer-aliases", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var res struct {
			Groups []storage.CustomerAliasGroup `json:"groups"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}
		if len(res.Groups) != 0 {
			t.Errorf("expected 0 groups, got %d", len(res.Groups))
		}
	})

	// 2. Validation errors on PUT
	t.Run("PUT /api/v1/customer-aliases validation", func(t *testing.T) {
		// empty alias
		req, _ := http.NewRequest("PUT", "/api/v1/customer-aliases", strings.NewReader(`{"alias":"","canonical":"RS PKU"}`))
		req.Header.Set("Content-Type", "application/json")
		resp, _ := srv.App().Test(req)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("expected 400 for empty alias, got %d", resp.StatusCode)
		}

		// alias == canonical
		// exact alias == canonical
		req, _ = http.NewRequest("PUT", "/api/v1/customer-aliases", strings.NewReader(`{"alias":"RS PKU","canonical":"RS PKU"}`))
		req.Header.Set("Content-Type", "application/json")
		resp, _ = srv.App().Test(req)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("expected 400 for identical alias and canonical, got %d", resp.StatusCode)
		}

		// case-only alias is valid
		req, _ = http.NewRequest("PUT", "/api/v1/customer-aliases", strings.NewReader(`{"alias":"RSUD NARMADA","canonical":"RSUD Narmada"}`))
		req.Header.Set("Content-Type", "application/json")
		resp, _ = srv.App().Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("expected 200 for case-only alias, got %d", resp.StatusCode)
		}
	})

	// 3. Successfully add aliases with linked area
	t.Run("PUT /api/v1/customer-aliases success", func(t *testing.T) {
		body1 := `{"alias":"PKU Muhammadiyah Hospital","canonical":"RS PKU Muhammadiyah","area":"Lombok Barat"}`
		req1, _ := http.NewRequest("PUT", "/api/v1/customer-aliases", strings.NewReader(body1))
		req1.Header.Set("Content-Type", "application/json")
		resp1, err := srv.App().Test(req1)
		if err != nil || resp1.StatusCode != http.StatusOK {
			t.Fatalf("failed to add alias 1: status=%d err=%v", resp1.StatusCode, err)
		}

		body2 := `{"alias":"PKU Muhammadiyah","canonical":"RS PKU Muhammadiyah","area":"Lombok Barat"}`
		req2, _ := http.NewRequest("PUT", "/api/v1/customer-aliases", strings.NewReader(body2))
		req2.Header.Set("Content-Type", "application/json")
		resp2, err := srv.App().Test(req2)
		if err != nil || resp2.StatusCode != http.StatusOK {
			t.Fatalf("failed to add alias 2: status=%d err=%v", resp2.StatusCode, err)
		}
	})

	// 4. GET /api/v1/customer-aliases returns grouped alias with area
	t.Run("GET /api/v1/customer-aliases grouped response", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/customer-aliases", nil)
		resp, err := srv.App().Test(req)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("failed to get customer aliases: status=%d err=%v", resp.StatusCode, err)
		}
		defer resp.Body.Close()
		var res struct {
			Groups []storage.CustomerAliasGroup `json:"groups"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
			t.Fatalf("decode failed: %v", err)
		}
		if len(res.Groups) != 2 {
			t.Fatalf("expected 2 groups, got %d", len(res.Groups))
		}
		var grp *storage.CustomerAliasGroup
		for i := range res.Groups {
			if res.Groups[i].Canonical == "RS PKU Muhammadiyah" {
				grp = &res.Groups[i]
				break
			}
		}
		if grp == nil || grp.Area != "Lombok Barat" || len(grp.Aliases) != 2 {
			t.Errorf("unexpected PKU group content: %+v", grp)
		}
	})

	// 5. Test Worker sync with alias canonicalization and linked area
	t.Run("Worker Sync applies customer aliases and linked area", func(t *testing.T) {
		sourceItems := []model.NormalizedItem{
			{
				RowIndex:    2,
				Tanggal:     model.ParseDate("05/01/2026"),
				Customer:    "PKU Muhammadiyah",
				NamaBarang:  "Item 1",
				Jumlah:      "5",
				StatusOrder: "SELESAI",
			},
			{
				RowIndex:    3,
				Tanggal:     model.ParseDate("05/01/2026"),
				Customer:    "PKU Muhammadiyah Hospital",
				NamaBarang:  "Item 2",
				Jumlah:      "3",
				StatusOrder: "SELESAI",
			},
		}

		mockFetcher := worker.FetcherFunc(func(ctx context.Context, aliases map[string]model.CustomerAlias) ([]model.NormalizedItem, []model.Order, error) {
			itemsCopy := make([]model.NormalizedItem, len(sourceItems))
			copy(itemsCopy, sourceItems)
			for i := range itemsCopy {
				key := strings.ToLower(strings.TrimSpace(itemsCopy[i].Customer))
				if mapping, ok := aliases[key]; ok {
					if mapping.Canonical != "" {
						itemsCopy[i].Customer = mapping.Canonical
					}
					if mapping.Area != "" {
						itemsCopy[i].Area = mapping.Area
					}
				}
			}
			orders := []model.Order{
				{
					ID:       "ORD-CANONICAL-1",
					Tanggal:  model.ParseDate("05/01/2026"),
					Customer: itemsCopy[0].Customer,
					Area:     itemsCopy[0].Area,
					Items: []model.OrderItem{
						{RowIndex: 2, NamaBarang: "Item 1", Jumlah: "5", StatusOrder: "SELESAI"},
						{RowIndex: 3, NamaBarang: "Item 2", Jumlah: "3", StatusOrder: "SELESAI"},
					},
				},
			}
			return itemsCopy, orders, nil
		})

		w, err := worker.New(worker.Config{
			Interval:       15 * time.Minute,
			WorkHoursStart: "00:00",
			WorkHoursEnd:   "23:59",
			Timezone:       "Asia/Makassar",
		}, store, mockFetcher)
		if err != nil {
			t.Fatalf("failed to create worker: %v", err)
		}

		if err := w.RunOnce(context.Background(), true); err != nil {
			t.Fatalf("RunOnce failed: %v", err)
		}

		// Verify stored customer is canonical and area is Lombok Barat
		orders, total, err := store.GetOrders(context.Background(), storage.OrderFilter{})
		if err != nil || total != 1 {
			t.Fatalf("expected 1 order, got total=%d err=%v", total, err)
		}
		if orders[0].Customer != "RS PKU Muhammadiyah" || orders[0].Area != "Lombok Barat" {
			t.Errorf("expected canonical customer and Lombok Barat, got customer=%q area=%q", orders[0].Customer, orders[0].Area)
		}

		// Query orders by alias variant
		filterOrders, filterTotal, err := store.GetOrders(context.Background(), storage.OrderFilter{Customer: "PKU Muhammadiyah Hospital"})
		if err != nil || filterTotal != 1 {
			t.Errorf("expected query by alias to find canonical order, got total=%d err=%v", filterTotal, err)
		} else if filterOrders[0].Customer != "RS PKU Muhammadiyah" {
			t.Errorf("expected returned customer name to be canonical, got %s", filterOrders[0].Customer)
		}
	})

	// 6. DELETE /api/v1/customer-aliases/{alias}
	t.Run("DELETE /api/v1/customer-aliases/{alias}", func(t *testing.T) {
		req, _ := http.NewRequest("DELETE", "/api/v1/customer-aliases/PKU%20Muhammadiyah%20Hospital", nil)
		resp, err := srv.App().Test(req)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("delete failed: status=%d err=%v", resp.StatusCode, err)
		}

		// Verify 1 alias remains in group
		getReq, _ := http.NewRequest("GET", "/api/v1/customer-aliases", nil)
		getResp, _ := srv.App().Test(getReq)
		var res struct {
			Groups []storage.CustomerAliasGroup `json:"groups"`
		}
		_ = json.NewDecoder(getResp.Body).Decode(&res)
		if len(res.Groups) != 2 {
			t.Errorf("expected 2 alias groups after delete, got %+v", res.Groups)
		}
		for _, group := range res.Groups {
			if group.Canonical == "RS PKU Muhammadiyah" && (len(group.Aliases) != 1 || group.Aliases[0] != "PKU Muhammadiyah") {
				t.Errorf("expected PKU group to retain one alias, got %+v", group)
			}
		}
	})

}
func TestCustomerAliasAPIImmediatelyAggregatesExistingRows(t *testing.T) {
	srv, store, _ := setupTestServer(t)
	ctx := context.Background()
	items := []model.NormalizedItem{
		{RowIndex: 1, Customer: "RSUD NARMADA", NamaBarang: "Item 1", StatusOrder: "SELESAI"},
		{RowIndex: 2, Customer: "RSUD Narmada", Area: "Lombok Barat", NamaBarang: "Item 2", StatusOrder: "PENDING"},
	}
	orders := []model.Order{
		{ID: "alias-order", Customer: "RSUD NARMADA", Items: []model.OrderItem{{RowIndex: 1}}},
		{ID: "canonical-order", Customer: "RSUD Narmada", Area: "Lombok Barat", Items: []model.OrderItem{{RowIndex: 2}}},
	}
	if err := store.SyncMirror(ctx, items, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	putReq, _ := http.NewRequest("PUT", "/api/v1/customer-aliases", strings.NewReader(`{"alias":"RSUD NARMADA","canonical":"RSUD Narmada"}`))
	putReq.Header.Set("Content-Type", "application/json")
	putResp, err := srv.App().Test(putReq)
	if err != nil || putResp.StatusCode != http.StatusOK {
		t.Fatalf("setting case-only alias failed: status=%d err=%v", putResp.StatusCode, err)
	}

	customerReq, _ := http.NewRequest("GET", "/api/v1/customers?limit=10", nil)
	customerResp, err := srv.App().Test(customerReq)
	if err != nil || customerResp.StatusCode != http.StatusOK {
		t.Fatalf("listing customers failed: status=%d err=%v", customerResp.StatusCode, err)
	}
	var customers api.CustomersResponse
	if err := json.NewDecoder(customerResp.Body).Decode(&customers); err != nil {
		t.Fatalf("decoding customers failed: %v", err)
	}
	customerResp.Body.Close()
	if customers.Total != 1 || len(customers.Customers) != 1 || customers.Customers[0].Name != "RSUD Narmada" || customers.Customers[0].TotalOrders != 2 || customers.Customers[0].TotalItems != 2 {
		t.Fatalf("expected one aggregated canonical customer, got %+v", customers)
	}

	areaCustomersReq, _ := http.NewRequest("GET", "/api/v1/customers?area=Lombok%20Barat&limit=5", nil)
	areaCustomersResp, err := srv.App().Test(areaCustomersReq)
	if err != nil || areaCustomersResp.StatusCode != http.StatusOK {
		t.Fatalf("listing area customers failed: status=%d err=%v", areaCustomersResp.StatusCode, err)
	}
	var areaCustomers api.CustomersResponse
	if err := json.NewDecoder(areaCustomersResp.Body).Decode(&areaCustomers); err != nil {
		t.Fatalf("decoding area customers failed: %v", err)
	}
	areaCustomersResp.Body.Close()
	if areaCustomers.Total != 1 || len(areaCustomers.Customers) != 1 || areaCustomers.Customers[0].Name != "RSUD Narmada" || areaCustomers.Customers[0].TotalOrders != 2 {
		t.Fatalf("expected area customer aggregation under canonical name, got %+v", areaCustomers)
	}

	ordersReq, _ := http.NewRequest("GET", "/api/v1/orders?customer=RSUD%20NARMADA", nil)
	ordersResp, err := srv.App().Test(ordersReq)
	if err != nil || ordersResp.StatusCode != http.StatusOK {
		t.Fatalf("searching orders by alias failed: status=%d err=%v", ordersResp.StatusCode, err)
	}
	var ordersResult api.OrdersResponse
	if err := json.NewDecoder(ordersResp.Body).Decode(&ordersResult); err != nil {
		t.Fatalf("decoding orders failed: %v", err)
	}
	ordersResp.Body.Close()
	if ordersResult.Total != 2 || len(ordersResult.Orders) != 2 {
		t.Fatalf("expected alias search to return both orders, got %+v", ordersResult)
	}
	for _, order := range ordersResult.Orders {
		if order.Customer != "RSUD Narmada" {
			t.Errorf("expected canonical customer name in order response, got %q", order.Customer)
		}
	}

	searchReq, _ := http.NewRequest("GET", "/api/v1/search?q=RSUD%20NARMADA", nil)
	searchResp, err := srv.App().Test(searchReq)
	if err != nil || searchResp.StatusCode != http.StatusOK {
		t.Fatalf("searching by alias failed: status=%d err=%v", searchResp.StatusCode, err)
	}
	var searchResult struct {
		Customers struct {
			Total int `json:"total"`
		} `json:"customers"`
	}
	if err := json.NewDecoder(searchResp.Body).Decode(&searchResult); err != nil {
		t.Fatalf("decoding search results failed: %v", err)
	}
	searchResp.Body.Close()
	if searchResult.Customers.Total != 1 {
		t.Errorf("expected alias search to find canonical customer, got %+v", searchResult)
	}
}

func TestDeliveriesAPI(t *testing.T) {
	srv, store, _ := setupTestServer(t)

	// Populate item with multiple delivery pairs: "07/01/2026 (3), 03/02/2026 (1)"
	splitItem := model.NormalizedItem{
		RowIndex:          10,
		Tanggal:           model.ParseDate("02/01/2026"),
		Customer:          "RSUD Provinsi NTB",
		Area:              "Mataram",
		NamaBarang:        "Needle 23G",
		Jumlah:            "4",
		Satuan:            "BOX",
		TanggalPengiriman: "07/01/2026 (3), 03/02/2026 (1)",
		JumlahTerkirim:    "4",
		BelumTerkirim:     "0",
		StatusOrder:       "SELESAI",
	}
	plainItem := model.NormalizedItem{
		RowIndex:          11,
		Tanggal:           model.ParseDate("02/01/2026"),
		Customer:          "RSUD Provinsi NTB",
		Area:              "Mataram",
		NamaBarang:        "Spuit 3cc",
		Jumlah:            "10",
		Satuan:            "BOX",
		TanggalPengiriman: "15/01/2026",
		JumlahTerkirim:    "10",
		BelumTerkirim:     "0",
		StatusOrder:       "SELESAI",
	}
	orders := []model.Order{
		{
			ID:       "ORD-SPLIT-1",
			Tanggal:  model.ParseDate("02/01/2026"),
			Customer: "RSUD Provinsi NTB",
			Area:     "Mataram",
			Items: []model.OrderItem{
				{RowIndex: 10, NamaBarang: splitItem.NamaBarang, Jumlah: splitItem.Jumlah, TanggalPengiriman: splitItem.TanggalPengiriman},
				{RowIndex: 11, NamaBarang: plainItem.NamaBarang, Jumlah: plainItem.Jumlah, TanggalPengiriman: plainItem.TanggalPengiriman},
			},
		},
	}

	if err := store.SyncMirror(context.Background(), []model.NormalizedItem{splitItem, plainItem}, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	t.Run("GET /api/v1/deliveries lists split shipments", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/deliveries?sort=date&order=asc", nil)
		resp, err := srv.App().Test(req)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("request failed: status=%d err=%v", resp.StatusCode, err)
		}
		defer resp.Body.Close()

		var res struct {
			Total      int                    `json:"total"`
			Limit      int                    `json:"limit"`
			Offset     int                    `json:"offset"`
			Deliveries []storage.DeliveryItem `json:"deliveries"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
			t.Fatalf("failed to decode deliveries: %v", err)
		}

		// Total shipments should be 3 (2 from splitItem, 1 from plainItem)
		if res.Total != 3 || len(res.Deliveries) != 3 {
			t.Fatalf("expected 3 deliveries, got total=%d len=%d", res.Total, len(res.Deliveries))
		}

		// First shipment should be 07/01/2026 with quantity 3
		d0 := res.Deliveries[0]
		if d0.DeliveryDate != "2026-01-07" || d0.ShippedQuantity != "3" || d0.ShipmentIndex != 0 || d0.ShipmentCount != 2 {
			t.Errorf("unexpected d0: %+v", d0)
		}
		if d0.Item.NamaBarang != "Needle 23G" || d0.Item.Customer != "RSUD Provinsi NTB" {
			t.Errorf("unexpected d0 item: %+v", d0.Item)
		}
		if d0.Item.OrderID != "ORD-SPLIT-1" {
			t.Errorf("expected d0 item order_id ORD-SPLIT-1, got %q", d0.Item.OrderID)
		}
	})

	t.Run("GET /api/v1/deliveries filter by customer", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/deliveries?customer=RSUD%20Provinsi", nil)
		resp, err := srv.App().Test(req)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("request failed: status=%d err=%v", resp.StatusCode, err)
		}
		defer resp.Body.Close()
		var res struct {
			Total int `json:"total"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&res)
		if res.Total != 3 {
			t.Errorf("expected 3 deliveries for RSUD Provinsi, got %d", res.Total)
		}
	})
	t.Run("GET /api/v1/deliveries default sort is date DESC", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/deliveries", nil)
		resp, err := srv.App().Test(req)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("request failed: status=%d err=%v", resp.StatusCode, err)
		}
		defer resp.Body.Close()
		var res struct {
			Deliveries []storage.DeliveryItem `json:"deliveries"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&res)
		if len(res.Deliveries) != 3 {
			t.Fatalf("expected 3 deliveries, got %d", len(res.Deliveries))
		}
		if res.Deliveries[0].DeliveryDate != "2026-02-03" {
			t.Errorf("expected first delivery to be newest (2026-02-03), got %s", res.Deliveries[0].DeliveryDate)
		}
	})

	t.Run("GET /api/v1/deliveries/stats returns aggregated metrics", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/deliveries/stats", nil)
		resp, err := srv.App().Test(req)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("request failed: status=%d err=%v", resp.StatusCode, err)
		}
		defer resp.Body.Close()
		var stats storage.DeliveryStats
		if err := json.NewDecoder(resp.Body).Decode(&stats); err != nil {
			t.Fatalf("failed to decode stats: %v", err)
		}
		if stats.TotalScheduled != 3 {
			t.Errorf("expected 3 total scheduled, got %d", stats.TotalScheduled)
		}
		if stats.Completed != 3 {
			t.Errorf("expected 3 completed, got %d", stats.Completed)
		}
		if stats.Pending != 0 {
			t.Errorf("expected 0 pending, got %d", stats.Pending)
		}
	})

	t.Run("GET /api/v1/items remains unchanged with raw date strings", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/items", nil)
		resp, err := srv.App().Test(req)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("request failed: status=%d err=%v", resp.StatusCode, err)
		}
		defer resp.Body.Close()
		var res struct {
			Total int                    `json:"total"`
			Items []model.NormalizedItem `json:"items"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&res)
		if res.Total != 2 || len(res.Items) != 2 {
			t.Fatalf("expected 2 items, got total=%d len=%d", res.Total, len(res.Items))
		}
		if res.Items[0].OrderID != "ORD-SPLIT-1" {
			t.Errorf("expected item order_id ORD-SPLIT-1, got %q", res.Items[0].OrderID)
		}
		if res.Items[0].TanggalPengiriman != "07/01/2026 (3), 03/02/2026 (1)" {
			t.Errorf("items endpoint changed raw tanggal_pengiriman: %s", res.Items[0].TanggalPengiriman)
		}
	})
}
func TestOrdersAPI_StatusNormalizationHyphen(t *testing.T) {
	srv, store, _ := setupTestServer(t)

	item := model.NormalizedItem{
		RowIndex:    1,
		Tanggal:     model.ParseDate("10/01/2026"),
		Customer:    "RS Hyphen",
		Area:        "Mataram",
		NamaBarang:  "Hyphen Item",
		Jumlah:      "5",
		StatusOrder: "-",
	}
	order := model.Order{
		ID:       "ORD-HYPHEN-API",
		Tanggal:  model.ParseDate("10/01/2026"),
		Customer: "RS Hyphen",
		Area:     "Mataram",
		Items: []model.OrderItem{
			{RowIndex: 1, NamaBarang: "Hyphen Item", Jumlah: "5"},
		},
	}
	if err := store.SyncMirror(context.Background(), []model.NormalizedItem{item}, []model.Order{order}); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	req, _ := http.NewRequest("GET", "/api/v1/orders?status=BELUM%20SELESAI", nil)
	resp, err := srv.App().Test(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("request failed: status=%d err=%v", resp.StatusCode, err)
	}
	defer resp.Body.Close()

	var res struct {
		Total  int           `json:"total"`
		Orders []model.Order `json:"orders"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		t.Fatalf("failed to decode orders: %v", err)
	}
	if res.Total != 1 || len(res.Orders) != 1 || res.Orders[0].ID != "ORD-HYPHEN-API" {
		t.Errorf("expected ORD-HYPHEN-API when querying BELUM SELESAI, got total=%d len=%d res=%+v", res.Total, len(res.Orders), res)
	}
}

func TestCustomerAliasExportImport(t *testing.T) {
	srv, store, _ := setupTestServer(t)
	ctx := context.Background()

	// Seed some aliases
	if err := store.SetCustomerAlias(ctx, "Alias One", "Canonical One", "Area One"); err != nil {
		t.Fatalf("SetCustomerAlias failed: %v", err)
	}
	if err := store.SetCustomerAlias(ctx, "O'Brien Clinic", "Dr. O'Brien", "West Area"); err != nil {
		t.Fatalf("SetCustomerAlias failed: %v", err)
	}

	t.Run("GET export returns valid JSON with headers", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/customer-aliases/export", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		ct := resp.Header.Get("Content-Type")
		if !strings.Contains(ct, "application/json") {
			t.Errorf("expected application/json Content-Type, got %s", ct)
		}
		cd := resp.Header.Get("Content-Disposition")
		if !strings.Contains(cd, "customer-aliases.json") {
			t.Errorf("expected Content-Disposition to contain customer-aliases.json, got %s", cd)
		}
		cc := resp.Header.Get("Cache-Control")
		if cc != "no-store" {
			t.Errorf("expected Cache-Control: no-store, got %s", cc)
		}

		var doc storage.CustomerAliasesDocument
		if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
			t.Fatalf("failed to decode JSON export: %v", err)
		}
		if doc.Version != 1 {
			t.Errorf("expected version 1, got %d", doc.Version)
		}
		if len(doc.Aliases) != 2 {
			t.Fatalf("expected 2 aliases in export, got %d", len(doc.Aliases))
		}
	})

	t.Run("POST import with application/json body merge", func(t *testing.T) {
		jsonBody := `{"version":1,"aliases":[{"alias":"Alias Two","canonical":"Canonical Two","area":"Area Two"}]}`
		req, _ := http.NewRequest("POST", "/api/v1/customer-aliases/import?mode=merge", strings.NewReader(jsonBody))
		req.Header.Set("Content-Type", "application/json")

		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(resp.Body)
			t.Fatalf("expected 200, got %d: %s", resp.StatusCode, string(body))
		}

		var res struct {
			Status   string   `json:"status"`
			Imported int      `json:"imported"`
			Skipped  int      `json:"skipped"`
			Errors   []string `json:"errors"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}
		if res.Status != "ok" || res.Imported != 1 || res.Skipped != 0 {
			t.Errorf("unexpected import result: %+v", res)
		}

		// Verify existing aliases are retained in merge mode
		flat, err := store.GetCustomerAliasesFlat(ctx)
		if err != nil {
			t.Fatalf("GetCustomerAliasesFlat failed: %v", err)
		}
		if len(flat) != 3 {
			t.Errorf("expected 3 aliases after merge import, got %d", len(flat))
		}
	})

	t.Run("POST import with multipart form file replace", func(t *testing.T) {
		jsonContent := `{"version":1,"aliases":[{"alias":"Replaced Alias","canonical":"Replaced Canonical","area":"Replaced Area"}]}`
		var b bytes.Buffer
		w := multipart.NewWriter(&b)
		part, err := w.CreateFormFile("file", "backup.json")
		if err != nil {
			t.Fatalf("CreateFormFile failed: %v", err)
		}
		if _, err := part.Write([]byte(jsonContent)); err != nil {
			t.Fatalf("write to part failed: %v", err)
		}
		w.Close()

		req, _ := http.NewRequest("POST", "/api/v1/customer-aliases/import?mode=replace", &b)
		req.Header.Set("Content-Type", w.FormDataContentType())

		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(resp.Body)
			t.Fatalf("expected 200, got %d: %s", resp.StatusCode, string(body))
		}

		var res struct {
			Status   string `json:"status"`
			Imported int    `json:"imported"`
			Skipped  int    `json:"skipped"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&res)
		if res.Imported != 1 {
			t.Errorf("expected 1 imported, got %+v", res)
		}

		flat, err := store.GetCustomerAliasesFlat(ctx)
		if err != nil {
			t.Fatalf("GetCustomerAliasesFlat failed: %v", err)
		}
		if len(flat) != 1 || flat[0].Alias != "Replaced Alias" {
			t.Errorf("expected exactly 1 replaced alias, got: %+v", flat)
		}
	})

	t.Run("POST import invalid mode returns 400", func(t *testing.T) {
		req, _ := http.NewRequest("POST", "/api/v1/customer-aliases/import?mode=invalid_mode", strings.NewReader(`{"version":1,"aliases":[]}`))
		req.Header.Set("Content-Type", "application/json")

		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("expected 400 for invalid mode, got %d", resp.StatusCode)
		}
	})

	t.Run("POST import empty body returns 400", func(t *testing.T) {
		req, _ := http.NewRequest("POST", "/api/v1/customer-aliases/import?mode=merge", strings.NewReader("   "))
		req.Header.Set("Content-Type", "application/json")

		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("expected 400 for empty body, got %d", resp.StatusCode)
		}
	})

	t.Run("POST import non-JSON SQL body returns 400", func(t *testing.T) {
		req, _ := http.NewRequest("POST", "/api/v1/customer-aliases/import?mode=merge", strings.NewReader("INSERT INTO customer_aliases VALUES ('a','b','c');"))
		req.Header.Set("Content-Type", "application/sql")

		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("expected 400 for SQL body, got %d", resp.StatusCode)
		}
	})

	t.Run("POST import malformed JSON returns 400", func(t *testing.T) {
		req, _ := http.NewRequest("POST", "/api/v1/customer-aliases/import?mode=merge", strings.NewReader(`{invalid json`))
		req.Header.Set("Content-Type", "application/json")

		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("expected 400 for malformed json, got %d", resp.StatusCode)
		}
	})

	t.Run("POST import unsupported version returns 400", func(t *testing.T) {
		req, _ := http.NewRequest("POST", "/api/v1/customer-aliases/import?mode=merge", strings.NewReader(`{"version":99,"aliases":[]}`))
		req.Header.Set("Content-Type", "application/json")

		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("expected 400 for unsupported version, got %d", resp.StatusCode)
		}
	})

	t.Run("POST import row with alias equal to canonical returns 400", func(t *testing.T) {
		jsonBody := `{"version":1,"aliases":[{"alias":"Same Name","canonical":"Same Name","area":""}]}`
		req, _ := http.NewRequest("POST", "/api/v1/customer-aliases/import?mode=merge", strings.NewReader(jsonBody))
		req.Header.Set("Content-Type", "application/json")

		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", resp.StatusCode)
		}
	})

	t.Run("POST import empty aliases array returns 200", func(t *testing.T) {
		jsonBody := `{"version":1,"aliases":[]}`
		req, _ := http.NewRequest("POST", "/api/v1/customer-aliases/import?mode=merge", strings.NewReader(jsonBody))
		req.Header.Set("Content-Type", "application/json")

		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var res struct {
			Status   string `json:"status"`
			Imported int    `json:"imported"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&res)
		if res.Imported != 0 {
			t.Errorf("expected 0 imported on empty aliases, got %d", res.Imported)
		}
	})

	t.Run("POST import atomicity in replace mode", func(t *testing.T) {
		// Existing store has 1 alias ("Replaced Alias")
		// Attempt replace with 1 valid alias + 1 self alias
		jsonBody := `{"version":1,"aliases":[{"alias":"Valid","canonical":"Target"},{"alias":"Self","canonical":"Self"}]}`
		req, _ := http.NewRequest("POST", "/api/v1/customer-aliases/import?mode=replace", strings.NewReader(jsonBody))
		req.Header.Set("Content-Type", "application/json")

		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", resp.StatusCode)
		}

		// Preexisting alias must not be deleted
		flat, err := store.GetCustomerAliasesFlat(ctx)
		if err != nil {
			t.Fatalf("GetCustomerAliasesFlat failed: %v", err)
		}
		if len(flat) != 1 || flat[0].Alias != "Replaced Alias" {
			t.Fatalf("atomicity violated: expected preexisting alias retained, got %+v", flat)
		}
	})

	t.Run("POST import payload too large returns 413", func(t *testing.T) {
		largeBody := make([]byte, (5<<20)+1024)
		req, _ := http.NewRequest("POST", "/api/v1/customer-aliases/import?mode=merge", bytes.NewReader(largeBody))
		req.Header.Set("Content-Type", "application/json")

		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusRequestEntityTooLarge {
			t.Errorf("expected 413 for oversized body, got %d", resp.StatusCode)
		}
	})

	t.Run("Round-trip export and import replace into fresh store", func(t *testing.T) {
		srvFresh, storeFresh, _ := setupTestServer(t)

		// 1. Export from srv
		reqExport, _ := http.NewRequest("GET", "/api/v1/customer-aliases/export", nil)
		respExport, err := srv.App().Test(reqExport)
		if err != nil || respExport.StatusCode != http.StatusOK {
			t.Fatalf("export failed: %v", err)
		}
		defer respExport.Body.Close()
		dumpData, _ := io.ReadAll(respExport.Body)

		// 2. Import replace into srvFresh
		reqImport, _ := http.NewRequest("POST", "/api/v1/customer-aliases/import?mode=replace", bytes.NewReader(dumpData))
		reqImport.Header.Set("Content-Type", "application/json")
		respImport, err := srvFresh.App().Test(reqImport)
		if err != nil || respImport.StatusCode != http.StatusOK {
			t.Fatalf("import failed: %v", err)
		}
		defer respImport.Body.Close()

		// 3. Verify counts match
		aliasesOriginal, _ := store.GetCustomerAliasesFlat(ctx)
		aliasesFresh, _ := storeFresh.GetCustomerAliasesFlat(ctx)
		if len(aliasesOriginal) != len(aliasesFresh) {
			t.Fatalf("count mismatch: original has %d, fresh has %d", len(aliasesOriginal), len(aliasesFresh))
		}
	})
}

func TestOrdersAndItems_FilteringAndSortingAPI(t *testing.T) {
	srv, store, _ := setupTestServer(t)
	ctx := context.Background()

	customItems := []model.NormalizedItem{
		{
			RowIndex:     10,
			Tanggal:      model.ParseDate("15/01/2026"),
			Customer:     "Hospital Alpha",
			StatusOrder:  "BELUM SELESAI",
			StatusBarang: "STOK GUDANG",
			NamaBarang:   "Syringe",
		},
		{
			RowIndex:     11,
			Tanggal:      model.ParseDate("14/01/2026"),
			Customer:     "Hospital Beta",
			StatusOrder:  "PROSES",
			StatusBarang: "VENDOR TRANSIT",
			NamaBarang:   "Catheter",
		},
	}
	customOrders := []model.Order{
		{
			ID:       "ORD-ALPHA",
			Tanggal:  model.ParseDate("15/01/2026"),
			Customer: "Hospital Alpha",
			Items:    []model.OrderItem{{RowIndex: 10, StatusOrder: "BELUM SELESAI", StatusBarang: "STOK GUDANG"}},
		},
		{
			ID:       "ORD-BETA",
			Tanggal:  model.ParseDate("14/01/2026"),
			Customer: "Hospital Beta",
			Items:    []model.OrderItem{{RowIndex: 11, StatusOrder: "PROSES", StatusBarang: "VENDOR TRANSIT"}},
		},
	}
	if err := store.SyncMirror(ctx, customItems, customOrders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	// Test 1: GET /api/v1/orders?status=BELUM SELESAI
	req1, _ := http.NewRequest("GET", "/api/v1/orders?status=BELUM%20SELESAI", nil)
	resp1, err := srv.App().Test(req1)
	if err != nil || resp1.StatusCode != http.StatusOK {
		t.Fatalf("GET orders BELUM SELESAI failed: %v, code=%d", err, resp1.StatusCode)
	}
	var ordersBody struct {
		Total  int           `json:"total"`
		Orders []model.Order `json:"orders"`
	}
	_ = json.NewDecoder(resp1.Body).Decode(&ordersBody)
	if ordersBody.Total != 1 || len(ordersBody.Orders) != 1 || ordersBody.Orders[0].ID != "ORD-ALPHA" {
		t.Fatalf("expected 1 order ORD-ALPHA, got %d orders", ordersBody.Total)
	}

	// Test 2: GET /api/v1/items?status_barang=STOK GUDANG
	req2, _ := http.NewRequest("GET", "/api/v1/items?status_barang=STOK%20GUDANG", nil)
	resp2, err := srv.App().Test(req2)
	if err != nil || resp2.StatusCode != http.StatusOK {
		t.Fatalf("GET items STOK GUDANG failed: %v, code=%d", err, resp2.StatusCode)
	}
	var itemsBody struct {
		Total int                    `json:"total"`
		Items []model.NormalizedItem `json:"items"`
	}
	_ = json.NewDecoder(resp2.Body).Decode(&itemsBody)
	if itemsBody.Total != 1 || len(itemsBody.Items) != 1 || itemsBody.Items[0].RowIndex != 10 {
		t.Fatalf("expected 1 item with RowIndex 10, got %d items", itemsBody.Total)
	}

	// Test 3: GET /api/v1/items?status_barang=OTHER
	req3, _ := http.NewRequest("GET", "/api/v1/items?status_barang=OTHER", nil)
	resp3, err := srv.App().Test(req3)
	if err != nil || resp3.StatusCode != http.StatusOK {
		t.Fatalf("GET items status_barang=OTHER failed: %v, code=%d", err, resp3.StatusCode)
	}
	var itemsBodyOther struct {
		Total int                    `json:"total"`
		Items []model.NormalizedItem `json:"items"`
	}
	_ = json.NewDecoder(resp3.Body).Decode(&itemsBodyOther)
	if itemsBodyOther.Total != 1 || len(itemsBodyOther.Items) != 1 || itemsBodyOther.Items[0].StatusBarang != "VENDOR TRANSIT" {
		t.Fatalf("expected 1 item with VENDOR TRANSIT, got %d items", itemsBodyOther.Total)
	}

	// Test 4: GET /api/v1/items/export?status_barang=OTHER
	req4, _ := http.NewRequest("GET", "/api/v1/items/export?status_barang=OTHER", nil)
	resp4, err := srv.App().Test(req4)
	if err != nil || resp4.StatusCode != http.StatusOK {
		t.Fatalf("GET items/export failed: %v, code=%d", err, resp4.StatusCode)
	}
	defer resp4.Body.Close()
	csvBytes, _ := io.ReadAll(resp4.Body)
	csvStr := string(csvBytes)
	if !strings.Contains(csvStr, "VENDOR TRANSIT") || strings.Contains(csvStr, "STOK GUDANG") {
		t.Fatalf("expected exported CSV to include VENDOR TRANSIT and exclude STOK GUDANG, got: %s", csvStr)
	}
}

func TestOrdersAndItems_SortingHTTP(t *testing.T) {
	srv, store, _ := setupTestServer(t)
	ctx := context.Background()

	items := []model.NormalizedItem{
		{RowIndex: 1, Tanggal: model.ParseDate("10/01/2026"), Customer: "Zebra Hospital", StatusOrder: "SELESAI", NamaBarang: "Item Z"},
		{RowIndex: 2, Tanggal: model.ParseDate("10/01/2026"), Customer: "Alpha Hospital", StatusOrder: "SELESAI", NamaBarang: "Item A"},
	}
	orders := []model.Order{
		{ID: "ORD-Z", Tanggal: model.ParseDate("10/01/2026"), Customer: "Zebra Hospital", Items: []model.OrderItem{{RowIndex: 1, StatusOrder: "SELESAI"}}},
		{ID: "ORD-A", Tanggal: model.ParseDate("10/01/2026"), Customer: "Alpha Hospital", Items: []model.OrderItem{{RowIndex: 2, StatusOrder: "SELESAI"}}},
	}
	if err := store.SyncMirror(ctx, items, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	reqAsc, _ := http.NewRequest("GET", "/api/v1/orders?sort=customer&order=asc", nil)
	respAsc, err := srv.App().Test(reqAsc)
	if err != nil || respAsc.StatusCode != http.StatusOK {
		t.Fatalf("GET orders asc failed: %v", err)
	}
	var bodyAsc struct {
		Orders []model.Order `json:"orders"`
	}
	_ = json.NewDecoder(respAsc.Body).Decode(&bodyAsc)
	if len(bodyAsc.Orders) < 2 {
		t.Fatalf("expected at least 2 orders, got %d", len(bodyAsc.Orders))
	}
	t.Logf("Asc order 0: %s, order 1: %s", bodyAsc.Orders[0].Customer, bodyAsc.Orders[1].Customer)

	reqDesc, _ := http.NewRequest("GET", "/api/v1/orders?sort=customer&order=desc", nil)
	respDesc, err := srv.App().Test(reqDesc)
	if err != nil || respDesc.StatusCode != http.StatusOK {
		t.Fatalf("GET orders desc failed: %v", err)
	}
	var bodyDesc struct {
		Orders []model.Order `json:"orders"`
	}
	_ = json.NewDecoder(respDesc.Body).Decode(&bodyDesc)
	t.Logf("Desc order 0: %s, order 1: %s", bodyDesc.Orders[0].Customer, bodyDesc.Orders[1].Customer)

	if bodyAsc.Orders[0].Customer != "Alpha Hospital" {
		t.Errorf("expected Alpha Hospital first for asc, got %s", bodyAsc.Orders[0].Customer)
	}
	if bodyDesc.Orders[0].Customer != "Zebra Hospital" {
		t.Errorf("expected Zebra Hospital first for desc, got %s", bodyDesc.Orders[0].Customer)
	}
}

func TestAuthAndRBAC(t *testing.T) {
	jwtSecret := "test-jwt-secret-key-32-chars-long!"
	cfg := &config.Config{
		GoogleClientID:   "test-client-id.apps.googleusercontent.com",
		JWTSecret:        jwtSecret,
		SuperadminEmails: "superadmin@example.com",
	}

	srv, store, _ := setupTestServer(t, cfg)
	ctx := context.Background()
	grantDefaultUser(t, store, model.PermOrderRead)

	// Seed users with different roles
	guestUser, err := store.UpsertUser(ctx, "guest@example.com", "Guest User", "")
	if err != nil {
		t.Fatalf("failed to create guest user: %v", err)
	}
	normalUser, err := store.UpsertUser(ctx, "user@example.com", "Normal User", "")
	if err != nil {
		t.Fatalf("failed to create normal user: %v", err)
	}
	if err := store.AssignUserRole(ctx, storage.AccessContext{AuthDisabled: true}, "user@example.com", 2); err != nil {
		t.Fatalf("failed to set user role: %v", err)
	}
	normalUser.Role = "user"

	adminUser, err := store.UpsertUser(ctx, "admin@example.com", "Admin User", "")
	if err != nil {
		t.Fatalf("failed to create admin user: %v", err)
	}
	if err := store.AssignUserRole(ctx, storage.AccessContext{AuthDisabled: true}, "admin@example.com", 3); err != nil {
		t.Fatalf("failed to set admin role: %v", err)
	}
	adminUser.Role = "admin"

	superUser, err := store.UpsertUser(ctx, "superadmin@example.com", "Super User", "")
	if err != nil {
		t.Fatalf("failed to create superadmin user: %v", err)
	}

	superEmails := []string{"superadmin@example.com"}

	guestToken, _ := auth.GenerateToken(jwtSecret, guestUser, superEmails)
	userToken, _ := auth.GenerateToken(jwtSecret, normalUser, superEmails)
	adminToken, _ := auth.GenerateToken(jwtSecret, adminUser, superEmails)
	superToken, _ := auth.GenerateToken(jwtSecret, superUser, superEmails)

	// 1. Unauthenticated request to protected endpoint returns 401
	t.Run("unauthenticated request returns 401", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/orders", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("expected 401, got %d", resp.StatusCode)
		}
	})

	// 2. Health endpoint is public (returns 200 without cookie)
	t.Run("health endpoint is public 200", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/health", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("expected 200, got %d", resp.StatusCode)
		}
	})

	// 3. /auth/config is public
	t.Run("auth config endpoint is public", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/auth/config", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("expected 200, got %d", resp.StatusCode)
		}
	})

	// Orders require an explicit read grant or an implicit admin role.
	t.Run("GET /api/v1/orders guest gets 403", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/orders", nil)
		req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: guestToken})
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("expected 403 for guest on orders, got %d", resp.StatusCode)
		}
	})

	t.Run("GET /api/v1/orders with order read gets 200", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/orders", nil)
		req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: userToken})
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("expected 200 for user on orders, got %d", resp.StatusCode)
		}
	})

	t.Run("GET /api/v1/orders admin gets 200", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/orders", nil)
		req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: adminToken})
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("expected 200 for admin on orders, got %d", resp.StatusCode)
		}
	})

	// 5. POST /api/v1/sync requires admin
	// user -> 403, admin -> 200
	t.Run("POST /api/v1/sync user gets 403", func(t *testing.T) {
		req, _ := http.NewRequest("POST", "/api/v1/sync", nil)
		req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: userToken})
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("expected 403 for user on sync, got %d", resp.StatusCode)
		}
	})

	t.Run("POST /api/v1/sync admin gets 200", func(t *testing.T) {
		req, _ := http.NewRequest("POST", "/api/v1/sync", nil)
		req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: adminToken})
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("expected 200 for admin on sync, got %d", resp.StatusCode)
		}
	})

	// 6. User management endpoints require at least admin
	// user -> 403 (with no users array in response), admin -> 200, superadmin -> 200
	t.Run("GET /api/v1/admin/users user gets 403 with no users array", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/admin/users", nil)
		req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: userToken})
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("expected 403 for user on admin/users, got %d", resp.StatusCode)
		}
		var rawBody map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&rawBody); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}
		if _, exists := rawBody["users"]; exists {
			t.Errorf("unauthorized response must not contain users array")
		}
	})

	t.Run("GET /api/v1/admin/users admin gets 200 with users list", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/admin/users", nil)
		req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: adminToken})
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("expected 200 for admin on admin/users, got %d", resp.StatusCode)
		}
		var body struct {
			Users []model.User `json:"users"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}
		if len(body.Users) == 0 {
			t.Errorf("expected non-empty users list")
		}
	})

	t.Run("GET /api/v1/admin/users superadmin gets 200", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/admin/users", nil)
		req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: superToken})
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("expected 200 for superadmin on admin/users, got %d", resp.StatusCode)
		}
	})
	// 7. GET /auth/me
	t.Run("GET /auth/me returns current user info", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/auth/me", nil)
		req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: userToken})
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("expected 200, got %d", resp.StatusCode)
		}
	})

	t.Run("GET /auth/me unauthenticated returns 401", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/auth/me", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("expected 401, got %d", resp.StatusCode)
		}
	})

	// 8. POST /auth/logout
	t.Run("POST /auth/logout clears cookie", func(t *testing.T) {
		req, _ := http.NewRequest("POST", "/auth/logout", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("expected 200, got %d", resp.StatusCode)
		}
	})

	// 8b. PUT /api/v1/user/locale
	t.Run("PUT /api/v1/user/locale updates user locale", func(t *testing.T) {
		// Unauthenticated -> 401
		reqUnauth, _ := http.NewRequest("PUT", "/api/v1/user/locale", strings.NewReader(`{"locale": "en"}`))
		reqUnauth.Header.Set("Content-Type", "application/json")
		respUnauth, err := srv.App().Test(reqUnauth)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if respUnauth.StatusCode != http.StatusUnauthorized {
			t.Errorf("expected 401 for unauthenticated user locale update, got %d", respUnauth.StatusCode)
		}

		// Invalid locale -> 400
		reqInvalid, _ := http.NewRequest("PUT", "/api/v1/user/locale", strings.NewReader(`{"locale": "invalid"}`))
		reqInvalid.Header.Set("Content-Type", "application/json")
		reqInvalid.AddCookie(&http.Cookie{Name: "warehouse_session", Value: userToken})
		respInvalid, err := srv.App().Test(reqInvalid)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if respInvalid.StatusCode != http.StatusUnprocessableEntity && respInvalid.StatusCode != http.StatusBadRequest {
			t.Errorf("expected 422 or 400 for invalid locale, got %d", respInvalid.StatusCode)
		}

		// Valid locale -> 200
		reqValid, _ := http.NewRequest("PUT", "/api/v1/user/locale", strings.NewReader(`{"locale": "en"}`))
		reqValid.Header.Set("Content-Type", "application/json")
		reqValid.AddCookie(&http.Cookie{Name: "warehouse_session", Value: userToken})
		respValid, err := srv.App().Test(reqValid)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if respValid.StatusCode != http.StatusOK {
			t.Errorf("expected 200 for valid locale update, got %d", respValid.StatusCode)
		}

		// Verify /auth/me returns updated locale
		reqMe, _ := http.NewRequest("GET", "/auth/me", nil)
		reqMe.AddCookie(&http.Cookie{Name: "warehouse_session", Value: userToken})
		respMe, err := srv.App().Test(reqMe)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if respMe.StatusCode != http.StatusOK {
			t.Errorf("expected 200 on /auth/me, got %d", respMe.StatusCode)
		}
		var meBody struct {
			User struct {
				Email  string `json:"email"`
				Locale string `json:"locale"`
			} `json:"user"`
		}
		_ = json.NewDecoder(respMe.Body).Decode(&meBody)
		if meBody.User.Locale != "en" {
			t.Errorf("expected locale 'en' in /auth/me, got %q", meBody.User.Locale)
		}
	})

	// 9. POST /api/v1/admin/clear-database requires admin
	t.Run("POST /api/v1/admin/clear-database user gets 403, admin gets 200", func(t *testing.T) {
		reqUser, _ := http.NewRequest("POST", "/api/v1/admin/clear-database", nil)
		reqUser.AddCookie(&http.Cookie{Name: "warehouse_session", Value: userToken})
		respUser, _ := srv.App().Test(reqUser)
		if respUser.StatusCode != http.StatusForbidden {
			t.Errorf("expected 403 for user on clear-database, got %d", respUser.StatusCode)
		}

		reqAdmin, _ := http.NewRequest("POST", "/api/v1/admin/clear-database", nil)
		reqAdmin.AddCookie(&http.Cookie{Name: "warehouse_session", Value: adminToken})
		respAdmin, _ := srv.App().Test(reqAdmin)
		if respAdmin.StatusCode != http.StatusOK {
			t.Errorf("expected 200 for admin on clear-database, got %d", respAdmin.StatusCode)
		}
	})

	// 10. Database-backed role change applies immediately to existing session
	t.Run("database-backed role change applies immediately to existing session", func(t *testing.T) {
		// Demote admin to user in database
		if err := store.AssignUserRole(ctx, storage.AccessContext{AuthDisabled: true}, "admin@example.com", 2); err != nil {
			t.Fatalf("failed to demote admin: %v", err)
		}

		// /auth/me should immediately report "user"
		reqMe, _ := http.NewRequest("GET", "/auth/me", nil)
		reqMe.AddCookie(&http.Cookie{Name: "warehouse_session", Value: adminToken})
		respMe, err := srv.App().Test(reqMe)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if respMe.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", respMe.StatusCode)
		}
		var meBody struct {
			User struct {
				Role string `json:"role"`
			} `json:"user"`
		}
		_ = json.NewDecoder(respMe.Body).Decode(&meBody)
		if meBody.User.Role != "user" {
			t.Errorf("expected role user after demotion, got %s", meBody.User.Role)
		}

		// Admin-only endpoint (POST /api/v1/sync) now returns 403
		reqSync, _ := http.NewRequest("POST", "/api/v1/sync", nil)
		reqSync.AddCookie(&http.Cookie{Name: "warehouse_session", Value: adminToken})
		respSync, _ := srv.App().Test(reqSync)
		if respSync.StatusCode != http.StatusForbidden {
			t.Errorf("expected 403 for demoted admin on sync, got %d", respSync.StatusCode)
		}

		// The demoted account's new role still has order:read.
		reqOrders, _ := http.NewRequest("GET", "/api/v1/orders", nil)
		reqOrders.AddCookie(&http.Cookie{Name: "warehouse_session", Value: adminToken})
		respOrders, _ := srv.App().Test(reqOrders)
		if respOrders.StatusCode != http.StatusOK {
			t.Errorf("expected 200 for demoted admin on orders, got %d", respOrders.StatusCode)
		}

		// Restore admin role in DB
		if err := store.AssignUserRole(ctx, storage.AccessContext{AuthDisabled: true}, "admin@example.com", 3); err != nil {
			t.Fatalf("failed to restore admin: %v", err)
		}

		// Promote user to admin in database
		if err := store.AssignUserRole(ctx, storage.AccessContext{AuthDisabled: true}, "user@example.com", 3); err != nil {
			t.Fatalf("failed to promote user: %v", err)
		}

		// /auth/me should immediately report "admin"
		reqMePromoted, _ := http.NewRequest("GET", "/auth/me", nil)
		reqMePromoted.AddCookie(&http.Cookie{Name: "warehouse_session", Value: userToken})
		respMePromoted, _ := srv.App().Test(reqMePromoted)
		if respMePromoted.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", respMePromoted.StatusCode)
		}
		_ = json.NewDecoder(respMePromoted.Body).Decode(&meBody)
		if meBody.User.Role != "admin" {
			t.Errorf("expected role admin after promotion, got %s", meBody.User.Role)
		}

		// Admin-only endpoint now succeeds 200 for newly promoted user
		reqSyncPromoted, _ := http.NewRequest("POST", "/api/v1/sync", nil)
		reqSyncPromoted.AddCookie(&http.Cookie{Name: "warehouse_session", Value: userToken})
		respSyncPromoted, _ := srv.App().Test(reqSyncPromoted)
		if respSyncPromoted.StatusCode != http.StatusOK {
			t.Errorf("expected 200 for promoted user on sync, got %d", respSyncPromoted.StatusCode)
		}

		// Revert user role back to "user"
		_ = store.AssignUserRole(ctx, storage.AccessContext{AuthDisabled: true}, "user@example.com", 2)
	})

	// 11. Profile update in database immediately reflected in /auth/me
	t.Run("profile update in database immediately reflected in /auth/me", func(t *testing.T) {
		_, err := store.UpsertUser(ctx, "user@example.com", "Updated Normal User", "https://example.com/avatar-updated.png")
		if err != nil {
			t.Fatalf("failed to update user profile: %v", err)
		}

		req, _ := http.NewRequest("GET", "/auth/me", nil)
		req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: userToken})
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var meBody struct {
			User struct {
				Name    string `json:"name"`
				Picture string `json:"picture"`
			} `json:"user"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&meBody)
		if meBody.User.Name != "Updated Normal User" {
			t.Errorf("expected updated name, got %s", meBody.User.Name)
		}
		if meBody.User.Picture != "https://example.com/avatar-updated.png" {
			t.Errorf("expected updated picture, got %s", meBody.User.Picture)
		}
	})

	// 12. Deleted user row invalidates session and expires cookie
	t.Run("deleted user row invalidates session and expires cookie", func(t *testing.T) {
		tempUser, err := store.UpsertUser(ctx, "tempuser@example.com", "Temp User", "")
		if err != nil {
			t.Fatalf("failed to create temp user: %v", err)
		}
		_ = store.AssignUserRole(ctx, storage.AccessContext{AuthDisabled: true}, "tempuser@example.com", 2)
		tempUser.Role = "user"
		tempToken, _ := auth.GenerateToken(jwtSecret, tempUser, superEmails)

		// Valid before deletion
		reqPre, _ := http.NewRequest("GET", "/auth/me", nil)
		reqPre.AddCookie(&http.Cookie{Name: "warehouse_session", Value: tempToken})
		respPre, _ := srv.App().Test(reqPre)
		if respPre.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 before deletion, got %d", respPre.StatusCode)
		}

		// Delete user row from database
		if err := store.RemoveUser(ctx, storage.AccessContext{AuthDisabled: true}, "tempuser@example.com"); err != nil {
			t.Fatalf("failed to delete temp user: %v", err)
		}

		// /auth/me returns 401 and expires cookie
		reqMe, _ := http.NewRequest("GET", "/auth/me", nil)
		reqMe.AddCookie(&http.Cookie{Name: "warehouse_session", Value: tempToken})
		respMe, err := srv.App().Test(reqMe)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if respMe.StatusCode != http.StatusUnauthorized {
			t.Errorf("expected 401 for deleted user on /auth/me, got %d", respMe.StatusCode)
		}
		setCookieMe := strings.ToLower(respMe.Header.Get("Set-Cookie"))
		if !strings.Contains(setCookieMe, "warehouse_session=") || (!strings.Contains(setCookieMe, "max-age=0") && !strings.Contains(setCookieMe, "expires=")) {
			t.Errorf("expected Set-Cookie to expire warehouse_session, got: %s", respMe.Header.Get("Set-Cookie"))
		}
		// Protected API route (GET /api/v1/orders) returns 401 and expires cookie
		reqOrders, _ := http.NewRequest("GET", "/api/v1/orders", nil)
		reqOrders.AddCookie(&http.Cookie{Name: "warehouse_session", Value: tempToken})
		respOrders, err := srv.App().Test(reqOrders)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if respOrders.StatusCode != http.StatusUnauthorized {
			t.Errorf("expected 401 for deleted user on protected API route, got %d", respOrders.StatusCode)
		}
		setCookieOrders := strings.ToLower(respOrders.Header.Get("Set-Cookie"))
		if !strings.Contains(setCookieOrders, "warehouse_session=") || (!strings.Contains(setCookieOrders, "max-age=0") && !strings.Contains(setCookieOrders, "expires=")) {
			t.Errorf("expected Set-Cookie to expire warehouse_session on API route, got: %s", respOrders.Header.Get("Set-Cookie"))
		}
	})
	// 13. Admin and superadmin user management permissions
	t.Run("admin and superadmin user management permissions", func(t *testing.T) {
		// Admin can approve guest -> user
		_, err := store.UpsertUser(ctx, "guesttarget@example.com", "Guest Target", "")
		if err != nil {
			t.Fatalf("failed to create guest target: %v", err)
		}

		approveBody := strings.NewReader(`{"role_id": 2}`)
		reqApprove, _ := http.NewRequest("PUT", "/api/v1/admin/users/guesttarget@example.com/role", approveBody)
		reqApprove.Header.Set("Content-Type", "application/json")
		reqApprove.AddCookie(&http.Cookie{Name: "warehouse_session", Value: adminToken})
		respApprove, err := srv.App().Test(reqApprove)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if respApprove.StatusCode != http.StatusOK {
			t.Errorf("expected 200 for admin approving guest -> user, got %d", respApprove.StatusCode)
		}
		u, _ := store.GetUserByEmail(ctx, "guesttarget@example.com")
		if u == nil || u.Role != "user" {
			t.Errorf("expected guesttarget role to be user, got %v", u)
		}

		// Admin can assign a peer admin independently of guest approval.
		_, _ = store.UpsertUser(ctx, "guesttarget2@example.com", "Guest Target 2", "")
		reqApproveAdmin, _ := http.NewRequest("PUT", "/api/v1/admin/users/guesttarget2@example.com/role", strings.NewReader(`{"role_id": 3}`))
		reqApproveAdmin.Header.Set("Content-Type", "application/json")
		reqApproveAdmin.AddCookie(&http.Cookie{Name: "warehouse_session", Value: adminToken})
		respApproveAdmin, _ := srv.App().Test(reqApproveAdmin)
		if respApproveAdmin.StatusCode != http.StatusOK {
			t.Errorf("expected 200 for admin assigning admin role to guest, got %d", respApproveAdmin.StatusCode)
		}

		// Admin can reassign an approved account.
		reqChangeUser, _ := http.NewRequest("PUT", "/api/v1/admin/users/guesttarget@example.com/role", strings.NewReader(`{"role_id": 3}`))
		reqChangeUser.Header.Set("Content-Type", "application/json")
		reqChangeUser.AddCookie(&http.Cookie{Name: "warehouse_session", Value: adminToken})
		respChangeUser, _ := srv.App().Test(reqChangeUser)
		if respChangeUser.StatusCode != http.StatusOK {
			t.Errorf("expected 200 for admin changing user role, got %d", respChangeUser.StatusCode)
		}

		// Admin can delete guest target
		_, _ = store.UpsertUser(ctx, "guestdel@example.com", "Guest Del", "")
		reqDelGuest, _ := http.NewRequest("DELETE", "/api/v1/admin/users/guestdel@example.com", nil)
		reqDelGuest.AddCookie(&http.Cookie{Name: "warehouse_session", Value: adminToken})
		respDelGuest, _ := srv.App().Test(reqDelGuest)
		if respDelGuest.StatusCode != http.StatusOK {
			t.Errorf("expected 200 for admin deleting guest, got %d", respDelGuest.StatusCode)
		}
		delCheck, _ := store.GetUserByEmail(ctx, "guestdel@example.com")
		if delCheck != nil {
			t.Errorf("expected guestdel to be deleted from DB")
		}

		// Admin can delete an account with the admin assignment.
		reqDelUser, _ := http.NewRequest("DELETE", "/api/v1/admin/users/guesttarget@example.com", nil)
		reqDelUser.AddCookie(&http.Cookie{Name: "warehouse_session", Value: adminToken})
		respDelUser, _ := srv.App().Test(reqDelUser)
		if respDelUser.StatusCode != http.StatusOK {
			t.Errorf("expected 200 for admin deleting user, got %d", respDelUser.StatusCode)
		}

		// Admin can delete a peer admin.
		_, _ = store.UpsertUser(ctx, "otheradmin@example.com", "Other Admin", "")
		_ = store.AssignUserRole(ctx, storage.AccessContext{AuthDisabled: true}, "otheradmin@example.com", 3)
		reqDelOtherAdmin, _ := http.NewRequest("DELETE", "/api/v1/admin/users/otheradmin@example.com", nil)
		reqDelOtherAdmin.AddCookie(&http.Cookie{Name: "warehouse_session", Value: adminToken})
		respDelOtherAdmin, _ := srv.App().Test(reqDelOtherAdmin)
		if respDelOtherAdmin.StatusCode != http.StatusOK {
			t.Errorf("expected 200 for admin deleting other admin, got %d", respDelOtherAdmin.StatusCode)
		}

		// Admin cannot delete self
		reqDelSelf, _ := http.NewRequest("DELETE", "/api/v1/admin/users/admin@example.com", nil)
		reqDelSelf.AddCookie(&http.Cookie{Name: "warehouse_session", Value: adminToken})
		respDelSelf, _ := srv.App().Test(reqDelSelf)
		if respDelSelf.StatusCode != http.StatusForbidden {
			t.Errorf("expected 403 for admin deleting self, got %d", respDelSelf.StatusCode)
		}

		// Admin cannot delete configured superadmin
		reqDelSuper, _ := http.NewRequest("DELETE", "/api/v1/admin/users/superadmin@example.com", nil)
		reqDelSuper.AddCookie(&http.Cookie{Name: "warehouse_session", Value: adminToken})
		respDelSuper, _ := srv.App().Test(reqDelSuper)
		if respDelSuper.StatusCode != http.StatusForbidden {
			t.Errorf("expected 403 for deleting superadmin, got %d", respDelSuper.StatusCode)
		}

		// Superadmin CAN delete other admin
		reqSuperDelAdmin, _ := http.NewRequest("DELETE", "/api/v1/admin/users/guesttarget2@example.com", nil)
		reqSuperDelAdmin.AddCookie(&http.Cookie{Name: "warehouse_session", Value: superToken})
		respSuperDelAdmin, _ := srv.App().Test(reqSuperDelAdmin)
		if respSuperDelAdmin.StatusCode != http.StatusOK {
			t.Errorf("expected 200 for superadmin deleting admin, got %d", respSuperDelAdmin.StatusCode)
		}

		// Superadmin can assign user and admin roles to non-superadmin targets
		_, _ = store.UpsertUser(ctx, "supertestuser@example.com", "Super Test", "")
		_ = store.AssignUserRole(ctx, storage.AccessContext{AuthDisabled: true}, "supertestuser@example.com", 2)

		reqSuperPromote, _ := http.NewRequest("PUT", "/api/v1/admin/users/supertestuser@example.com/role", strings.NewReader(`{"role_id": 3}`))
		reqSuperPromote.Header.Set("Content-Type", "application/json")
		reqSuperPromote.AddCookie(&http.Cookie{Name: "warehouse_session", Value: superToken})
		respSuperPromote, _ := srv.App().Test(reqSuperPromote)
		if respSuperPromote.StatusCode != http.StatusOK {
			t.Errorf("expected 200 for superadmin promoting user to admin, got %d", respSuperPromote.StatusCode)
		}

		// Target not found returns 404 for role update and delete
		reqNotFoundRole, _ := http.NewRequest("PUT", "/api/v1/admin/users/notfound@example.com/role", strings.NewReader(`{"role_id": 2}`))
		reqNotFoundRole.Header.Set("Content-Type", "application/json")
		reqNotFoundRole.AddCookie(&http.Cookie{Name: "warehouse_session", Value: superToken})
		respNotFoundRole, _ := srv.App().Test(reqNotFoundRole)
		if respNotFoundRole.StatusCode != http.StatusNotFound {
			t.Errorf("expected 404 for non-existent user role update, got %d", respNotFoundRole.StatusCode)
		}

		reqNotFoundDel, _ := http.NewRequest("DELETE", "/api/v1/admin/users/notfound@example.com", nil)
		reqNotFoundDel.AddCookie(&http.Cookie{Name: "warehouse_session", Value: superToken})
		respNotFoundDel, _ := srv.App().Test(reqNotFoundDel)
		if respNotFoundDel.StatusCode != http.StatusNotFound {
			t.Errorf("expected 404 for non-existent user delete, got %d", respNotFoundDel.StatusCode)
		}
	})

	// 14. Storage unavailable returns 503
	t.Run("storage unavailable returns 503", func(t *testing.T) {
		srvNoStore := api.New(api.Config{
			Store:     nil,
			AppConfig: cfg,
		})

		reqMe, _ := http.NewRequest("GET", "/auth/me", nil)
		reqMe.AddCookie(&http.Cookie{Name: "warehouse_session", Value: userToken})
		respMe, _ := srvNoStore.App().Test(reqMe)
		if respMe.StatusCode != http.StatusServiceUnavailable {
			t.Errorf("expected 503 for auth/me when store is nil, got %d", respMe.StatusCode)
		}

		reqApi, _ := http.NewRequest("GET", "/api/v1/orders", nil)
		reqApi.AddCookie(&http.Cookie{Name: "warehouse_session", Value: userToken})
		respApi, _ := srvNoStore.App().Test(reqApi)
		if respApi.StatusCode != http.StatusServiceUnavailable {
			t.Errorf("expected 503 for api when store is nil, got %d", respApi.StatusCode)
		}
	})
}

func TestWorkdayPoliciesEndpoints(t *testing.T) {
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to open storage: %v", err)
	}
	defer store.Close()
	cfg := &config.Config{
		Timezone: "Asia/Makassar",
	}

	srv := api.New(api.Config{
		Store:     store,
		AppConfig: cfg,
	})

	// 1. Initial GET returns seeded baseline policy
	t.Run("initial GET returns baseline policy", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/workday-policies", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("GET /api/v1/workday-policies failed: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var body struct {
			Policies []model.WorkdayPolicy `json:"policies"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}
		if len(body.Policies) != 1 {
			t.Fatalf("expected 1 policy, got %d", len(body.Policies))
		}
		if body.Policies[0].EffectiveFrom != "0001-01-01" {
			t.Errorf("expected 0001-01-01, got %q", body.Policies[0].EffectiveFrom)
		}
		if len(body.Policies[0].WorkDays) != 6 {
			t.Errorf("expected 6 baseline workdays, got %d", len(body.Policies[0].WorkDays))
		}
	})

	// 2. PUT validation: empty list, noncanonical weekday, duplicate
	t.Run("PUT validation rejects invalid payloads with 400", func(t *testing.T) {
		badPayloads := []string{
			`{"work_days": []}`,
			`{"work_days": ["Senin"]}`,
			`{"work_days": ["mon"]}`,
			`{"work_days": ["Monday", "Monday"]}`,
			`{"work_days": ["Monday", "Tuesday", "Monday"]}`,
		}
		for _, payload := range badPayloads {
			req, _ := http.NewRequest("PUT", "/api/v1/workday-policies", strings.NewReader(payload))
			req.Header.Set("Content-Type", "application/json")
			resp, err := srv.App().Test(req)
			if err != nil {
				t.Fatalf("PUT failed: %v", err)
			}
			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("expected 400 for payload %s, got %d", payload, resp.StatusCode)
			}
		}
	})

	// 3. Successful PUT returns the saved policy, not the policy history.
	t.Run("successful PUT returns only the saved policy", func(t *testing.T) {
		loc, _ := time.LoadLocation("Asia/Makassar")
		expectedToday := time.Now().In(loc).Format("2006-01-02")

		putBody := `{"work_days": ["Monday", "Tuesday", "Wednesday", "Thursday", "Friday"]}`
		req, _ := http.NewRequest("PUT", "/api/v1/workday-policies", strings.NewReader(putBody))
		req.Header.Set("Content-Type", "application/json")
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("PUT /api/v1/workday-policies failed: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}

		var body struct {
			Policy   model.WorkdayPolicy   `json:"policy"`
			Policies []model.WorkdayPolicy `json:"policies"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}
		if body.Policies != nil || body.Policy.EffectiveFrom != expectedToday || len(body.Policy.WorkDays) != 5 {
			t.Fatalf("expected only today's five-day policy, got %+v", body)
		}
	})
}

func TestWorkdayPoliciesRBAC(t *testing.T) {
	jwtSecret := "test-jwt-secret-key-32-chars-long!"
	cfg := &config.Config{
		GoogleClientID: "test-client-id.apps.googleusercontent.com",
		JWTSecret:      jwtSecret,
		Timezone:       "Asia/Makassar",
	}
	srv, store, _ := setupTestServer(t, cfg)
	ctx := context.Background()
	grantDefaultUser(t, store, model.PermWorkdayRead)

	guestUser, _ := store.UpsertUser(ctx, "guest@example.com", "Guest", "")
	normalUser, _ := store.UpsertUser(ctx, "user@example.com", "User", "")
	_ = store.AssignUserRole(ctx, storage.AccessContext{AuthDisabled: true}, "user@example.com", 2)
	normalUser.Role = "user"
	adminUser, _ := store.UpsertUser(ctx, "admin@example.com", "Admin", "")
	_ = store.AssignUserRole(ctx, storage.AccessContext{AuthDisabled: true}, "admin@example.com", 3)
	adminUser.Role = "admin"

	guestToken, _ := auth.GenerateToken(jwtSecret, guestUser, nil)
	userToken, _ := auth.GenerateToken(jwtSecret, normalUser, nil)
	adminToken, _ := auth.GenerateToken(jwtSecret, adminUser, nil)

	// GET /api/v1/workday-policies: minRole user
	t.Run("GET /api/v1/workday-policies guest gets 403", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/workday-policies", nil)
		req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: guestToken})
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("expected 403 for guest on GET workday-policies, got %d", resp.StatusCode)
		}
	})

	t.Run("GET /api/v1/workday-policies user gets 200", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/workday-policies", nil)
		req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: userToken})
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("expected 200 for user on GET workday-policies, got %d", resp.StatusCode)
		}
	})

	// PUT /api/v1/workday-policies: minRole admin
	t.Run("PUT /api/v1/workday-policies user gets 403", func(t *testing.T) {
		req, _ := http.NewRequest("PUT", "/api/v1/workday-policies", strings.NewReader(`{"work_days":["Monday","Friday"]}`))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: userToken})
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("expected 403 for user on PUT workday-policies, got %d", resp.StatusCode)
		}
	})

	t.Run("PUT /api/v1/workday-policies admin gets 200", func(t *testing.T) {
		req, _ := http.NewRequest("PUT", "/api/v1/workday-policies", strings.NewReader(`{"work_days":["Monday","Friday"]}`))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: adminToken})
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("expected 200 for admin on PUT workday-policies, got %d", resp.StatusCode)
		}
	})
}

func TestPageDesignsEndpoints(t *testing.T) {
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to open storage: %v", err)
	}
	defer store.Close()

	srv := api.New(api.Config{
		Store: store,
	})

	// 1. Initial GET
	t.Run("initial GET returns empty list", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/page-designs", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("GET /api/v1/page-designs failed: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var body struct {
			Designs []model.PageDesign `json:"designs"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}
		if len(body.Designs) != 0 {
			t.Fatalf("expected 0 designs, got %d", len(body.Designs))
		}
	})

	// 2. POST validation failures
	t.Run("POST validation rejects missing required properties with 422", func(t *testing.T) {
		req, _ := http.NewRequest("POST", "/api/v1/page-designs", strings.NewReader(`{"name": "Incomplete"}`))
		req.Header.Set("Content-Type", "application/json")
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("POST failed: %v", err)
		}
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("expected 422 for missing properties, got %d", resp.StatusCode)
		}
	})

	t.Run("POST validation rejects invalid values with 400", func(t *testing.T) {
		invalidPayloads := []string{
			`{"name": "   ", "label_width_mm": 50, "label_height_mm": 20, "cols": 1, "rows": 1}`,
			`{"name": "Test", "label_width_mm": 0, "label_height_mm": 20, "cols": 1, "rows": 1}`,
			`{"name": "Test", "label_width_mm": 50, "label_height_mm": -1, "cols": 1, "rows": 1}`,
			`{"name": "Test", "label_width_mm": 50, "label_height_mm": 20, "cols": 0, "rows": 1}`,
			`{"name": "Test", "label_width_mm": 50, "label_height_mm": 20, "cols": 1, "rows": 0}`,
			`{"name": "Test", "label_width_mm": 50, "label_height_mm": 20, "cols": 1, "rows": 1, "paper_width_mm": -10}`,
			`{"name": "Test", "label_width_mm": 50, "label_height_mm": 20, "cols": 1, "rows": 1, "paper_height_mm": -10}`,
		}
		for _, payload := range invalidPayloads {
			req, _ := http.NewRequest("POST", "/api/v1/page-designs", strings.NewReader(payload))
			req.Header.Set("Content-Type", "application/json")
			resp, err := srv.App().Test(req)
			if err != nil {
				t.Fatalf("POST failed: %v", err)
			}
			if resp.StatusCode != http.StatusBadRequest {
				b, _ := io.ReadAll(resp.Body)
				t.Errorf("expected 400 for payload %s, got %d: %s", payload, resp.StatusCode, string(b))
			}
		}
	})

	var createdID int64

	// 3. POST create design
	t.Run("POST creates design and returns ID", func(t *testing.T) {
		payload := `{
			"name": "Tom & Jerry 108 Custom",
			"paper": "Sheet",
			"paper_width_mm": 210,
			"paper_height_mm": 297,
			"label_width_mm": 38,
			"label_height_mm": 19,
			"cols": 5,
			"rows": 14,
			"gap_x_mm": 2.5,
			"gap_y_mm": 1.5,
			"margin_top_mm": 10,
			"margin_left_mm": 5,
			"is_audit_sheet": false
		}`
		req, _ := http.NewRequest("POST", "/api/v1/page-designs", strings.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("POST failed: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			b, _ := io.ReadAll(resp.Body)
			t.Fatalf("expected 200, got %d: %s", resp.StatusCode, string(b))
		}
		var res struct {
			Status string `json:"status"`
			ID     int64  `json:"id"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}
		if res.Status != "ok" || res.ID <= 0 {
			t.Fatalf("expected ok and positive ID, got %+v", res)
		}
		createdID = res.ID
	})

	// 4. GET returns created design
	t.Run("GET returns created design", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/page-designs", nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("GET failed: %v", err)
		}
		var body struct {
			Designs []model.PageDesign `json:"designs"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}
		if len(body.Designs) != 1 {
			t.Fatalf("expected 1 design, got %d", len(body.Designs))
		}
		d := body.Designs[0]
		if d.ID != createdID || d.Name != "Tom & Jerry 108 Custom" || d.Cols != 5 || d.Rows != 14 {
			t.Errorf("design mismatch: %+v", d)
		}
	})

	// 5. PUT updates design
	t.Run("PUT updates design", func(t *testing.T) {
		updatePayload := `{
			"name": "Tom & Jerry 108 Renamed",
			"paper": "Sheet",
			"paper_width_mm": 210,
			"paper_height_mm": 297,
			"label_width_mm": 40,
			"label_height_mm": 20,
			"cols": 5,
			"rows": 14,
			"gap_x_mm": 2.5,
			"gap_y_mm": 1.5,
			"margin_top_mm": 10,
			"margin_left_mm": 5,
			"is_audit_sheet": true
		}`
		url := fmt.Sprintf("/api/v1/page-designs/%d", createdID)
		req, _ := http.NewRequest("PUT", url, strings.NewReader(updatePayload))
		req.Header.Set("Content-Type", "application/json")
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("PUT failed: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}

		// Verify change
		getReq, _ := http.NewRequest("GET", "/api/v1/page-designs", nil)
		getResp, _ := srv.App().Test(getReq)
		var body struct {
			Designs []model.PageDesign `json:"designs"`
		}
		_ = json.NewDecoder(getResp.Body).Decode(&body)
		if len(body.Designs) != 1 || body.Designs[0].Name != "Tom & Jerry 108 Renamed" || !body.Designs[0].IsAuditSheet {
			t.Errorf("expected updated design, got %+v", body.Designs)
		}

		// PUT non-existent returns 404
		req404, _ := http.NewRequest("PUT", "/api/v1/page-designs/9999", strings.NewReader(updatePayload))
		req404.Header.Set("Content-Type", "application/json")
		resp404, _ := srv.App().Test(req404)
		if resp404.StatusCode != http.StatusNotFound {
			t.Errorf("expected 404 for non-existent update, got %d", resp404.StatusCode)
		}
	})

	// 6. DELETE removes design
	t.Run("DELETE removes design", func(t *testing.T) {
		url := fmt.Sprintf("/api/v1/page-designs/%d", createdID)
		req, _ := http.NewRequest("DELETE", url, nil)
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("DELETE failed: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}

		// Verify empty
		getReq, _ := http.NewRequest("GET", "/api/v1/page-designs", nil)
		getResp, _ := srv.App().Test(getReq)
		var body struct {
			Designs []model.PageDesign `json:"designs"`
		}
		_ = json.NewDecoder(getResp.Body).Decode(&body)
		if len(body.Designs) != 0 {
			t.Errorf("expected 0 designs after delete, got %d", len(body.Designs))
		}

		// DELETE non-existent returns 404
		req404, _ := http.NewRequest("DELETE", "/api/v1/page-designs/9999", nil)
		resp404, _ := srv.App().Test(req404)
		if resp404.StatusCode != http.StatusNotFound {
			t.Errorf("expected 404 for non-existent delete, got %d", resp404.StatusCode)
		}
	})
	// 7. Custom and A5 paper dimensions persistence
	t.Run("POST and PUT custom paper dimensions", func(t *testing.T) {
		customPayload := `{
			"name": "Custom 100x200 Design",
			"paper": "Custom",
			"paper_width_mm": 100,
			"paper_height_mm": 200,
			"label_width_mm": 40,
			"label_height_mm": 20,
			"cols": 2,
			"rows": 8,
			"gap_x_mm": 2,
			"gap_y_mm": 2,
			"margin_top_mm": 5,
			"margin_left_mm": 5,
			"is_audit_sheet": false
		}`
		req, _ := http.NewRequest("POST", "/api/v1/page-designs", strings.NewReader(customPayload))
		req.Header.Set("Content-Type", "application/json")
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("POST failed: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var createRes struct {
			Status string `json:"status"`
			ID     int64  `json:"id"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&createRes)

		// Verify GET returns Custom paper and dimensions
		getReq, _ := http.NewRequest("GET", "/api/v1/page-designs", nil)
		getResp, _ := srv.App().Test(getReq)
		var body struct {
			Designs []model.PageDesign `json:"designs"`
		}
		_ = json.NewDecoder(getResp.Body).Decode(&body)
		if len(body.Designs) != 1 {
			t.Fatalf("expected 1 design, got %d", len(body.Designs))
		}
		d := body.Designs[0]
		if d.Paper != "Custom" || d.PaperWidthMM != 100 || d.PaperHeightMM != 200 {
			t.Errorf("expected Custom 100x200, got paper=%q %vx%v", d.Paper, d.PaperWidthMM, d.PaperHeightMM)
		}

		// Update to A5 (148x210)
		a5Payload := `{
			"name": "A5 148x210 Design",
			"paper": "A5",
			"paper_width_mm": 148,
			"paper_height_mm": 210,
			"label_width_mm": 40,
			"label_height_mm": 20,
			"cols": 2,
			"rows": 8,
			"gap_x_mm": 2,
			"gap_y_mm": 2,
			"margin_top_mm": 5,
			"margin_left_mm": 5,
			"is_audit_sheet": false
		}`
		putReq, _ := http.NewRequest("PUT", fmt.Sprintf("/api/v1/page-designs/%d", createRes.ID), strings.NewReader(a5Payload))
		putReq.Header.Set("Content-Type", "application/json")
		putResp, err := srv.App().Test(putReq)
		if err != nil || putResp.StatusCode != http.StatusOK {
			t.Fatalf("PUT failed: err=%v status=%d", err, putResp.StatusCode)
		}

		// Verify updated GET returns A5 paper and dimensions
		getReq2, _ := http.NewRequest("GET", "/api/v1/page-designs", nil)
		getResp2, _ := srv.App().Test(getReq2)
		var body2 struct {
			Designs []model.PageDesign `json:"designs"`
		}
		_ = json.NewDecoder(getResp2.Body).Decode(&body2)
		d2 := body2.Designs[0]
		if d2.Paper != "A5" || d2.PaperWidthMM != 148 || d2.PaperHeightMM != 210 {
			t.Errorf("expected A5 148x210, got paper=%q %vx%v", d2.Paper, d2.PaperWidthMM, d2.PaperHeightMM)
		}

		// Clean up
		delReq, _ := http.NewRequest("DELETE", fmt.Sprintf("/api/v1/page-designs/%d", createRes.ID), nil)
		_, _ = srv.App().Test(delReq)
	})
}

func TestPageDesignsRBAC(t *testing.T) {
	jwtSecret := "test-jwt-secret-key-32-chars-long!"
	cfg := &config.Config{
		GoogleClientID: "test-client-id.apps.googleusercontent.com",
		JWTSecret:      jwtSecret,
	}
	srv, store, _ := setupTestServer(t, cfg)
	ctx := context.Background()
	grantDefaultUser(t, store, model.PermDesignRead, model.PermPresetRead)

	guestUser, _ := store.UpsertUser(ctx, "guest@example.com", "Guest", "")
	normalUser, _ := store.UpsertUser(ctx, "user@example.com", "User", "")
	_ = store.AssignUserRole(ctx, storage.AccessContext{AuthDisabled: true}, "user@example.com", 2)
	normalUser.Role = "user"
	adminUser, _ := store.UpsertUser(ctx, "admin@example.com", "Admin", "")
	_ = store.AssignUserRole(ctx, storage.AccessContext{AuthDisabled: true}, "admin@example.com", 3)
	adminUser.Role = "admin"

	guestToken, _ := auth.GenerateToken(jwtSecret, guestUser, nil)
	userToken, _ := auth.GenerateToken(jwtSecret, normalUser, nil)
	adminToken, _ := auth.GenerateToken(jwtSecret, adminUser, nil)

	// GET /api/v1/page-designs: minRole user
	t.Run("GET /api/v1/page-designs guest gets 403", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/page-designs", nil)
		req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: guestToken})
		resp, _ := srv.App().Test(req)
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("expected 403 for guest on GET page-designs, got %d", resp.StatusCode)
		}
	})

	t.Run("GET /api/v1/page-designs user gets 200", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/page-designs", nil)
		req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: userToken})
		resp, _ := srv.App().Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("expected 200 for user on GET page-designs, got %d", resp.StatusCode)
		}
	})

	designPayload := `{
		"name": "RBAC Test",
		"paper": "A4",
		"paper_width_mm": 210,
		"paper_height_mm": 297,
		"label_width_mm": 50,
		"label_height_mm": 25,
		"cols": 2,
		"rows": 5,
		"gap_x_mm": 2,
		"gap_y_mm": 2,
		"margin_top_mm": 10,
		"margin_left_mm": 10,
		"is_audit_sheet": false
	}`

	// POST /api/v1/page-designs: minRole admin
	t.Run("POST /api/v1/page-designs user gets 403", func(t *testing.T) {
		req, _ := http.NewRequest("POST", "/api/v1/page-designs", strings.NewReader(designPayload))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: userToken})
		resp, _ := srv.App().Test(req)
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("expected 403 for user on POST page-designs, got %d", resp.StatusCode)
		}
	})

	var createdID int64
	t.Run("POST /api/v1/page-designs admin gets 200", func(t *testing.T) {
		req, _ := http.NewRequest("POST", "/api/v1/page-designs", strings.NewReader(designPayload))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: adminToken})
		resp, _ := srv.App().Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 for admin on POST page-designs, got %d", resp.StatusCode)
		}
		var res struct {
			Status string `json:"status"`
			ID     int64  `json:"id"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&res)
		createdID = res.ID
	})

	// PUT /api/v1/page-designs/{id}: minRole admin
	t.Run("PUT /api/v1/page-designs user gets 403", func(t *testing.T) {
		url := fmt.Sprintf("/api/v1/page-designs/%d", createdID)
		req, _ := http.NewRequest("PUT", url, strings.NewReader(designPayload))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: userToken})
		resp, _ := srv.App().Test(req)
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("expected 403 for user on PUT page-designs, got %d", resp.StatusCode)
		}
	})

	t.Run("PUT /api/v1/page-designs admin gets 200", func(t *testing.T) {
		url := fmt.Sprintf("/api/v1/page-designs/%d", createdID)
		req, _ := http.NewRequest("PUT", url, strings.NewReader(designPayload))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: adminToken})
		resp, _ := srv.App().Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("expected 200 for admin on PUT page-designs, got %d", resp.StatusCode)
		}
	})

	// DELETE /api/v1/page-designs/{id}: minRole admin
	t.Run("DELETE /api/v1/page-designs user gets 403", func(t *testing.T) {
		url := fmt.Sprintf("/api/v1/page-designs/%d", createdID)
		req, _ := http.NewRequest("DELETE", url, nil)
		req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: userToken})
		resp, _ := srv.App().Test(req)
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("expected 403 for user on DELETE page-designs, got %d", resp.StatusCode)
		}
	})

	t.Run("DELETE /api/v1/page-designs admin gets 200", func(t *testing.T) {
		url := fmt.Sprintf("/api/v1/page-designs/%d", createdID)
		req, _ := http.NewRequest("DELETE", url, nil)
		req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: adminToken})
		resp, _ := srv.App().Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("expected 200 for admin on DELETE page-designs, got %d", resp.StatusCode)
		}
	})
	layoutPresetPayload := `{"name":"RBAC Layout","label_layout":"[]"}`
	t.Run("GET /api/v1/label-layout-presets allows users", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/v1/label-layout-presets", nil)
		req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: userToken})
		resp, _ := srv.App().Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 for user listing layout presets, got %d", resp.StatusCode)
		}
	})
	t.Run("POST /api/v1/label-layout-presets restricts writes to admins", func(t *testing.T) {
		userReq, _ := http.NewRequest("POST", "/api/v1/label-layout-presets", strings.NewReader(layoutPresetPayload))
		userReq.Header.Set("Content-Type", "application/json")
		userReq.AddCookie(&http.Cookie{Name: "warehouse_session", Value: userToken})
		userResp, _ := srv.App().Test(userReq)
		if userResp.StatusCode != http.StatusForbidden {
			t.Errorf("expected 403 for user creating layout preset, got %d", userResp.StatusCode)
		}
		adminReq, _ := http.NewRequest("POST", "/api/v1/label-layout-presets", strings.NewReader(layoutPresetPayload))
		adminReq.Header.Set("Content-Type", "application/json")
		adminReq.AddCookie(&http.Cookie{Name: "warehouse_session", Value: adminToken})
		adminResp, _ := srv.App().Test(adminReq)
		if adminResp.StatusCode != http.StatusOK {
			t.Errorf("expected 200 for admin creating layout preset, got %d", adminResp.StatusCode)
		}
	})
}
func TestLabelLayoutPresetEndpoints(t *testing.T) {
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to open storage: %v", err)
	}
	defer store.Close()
	srv := api.New(api.Config{Store: store})

	layout := `[{"id":"itemName-1","type":"itemName","x":2,"y":3,"w":20,"h":4,"align":"center","fontScale":1,"visible":true}]`
	createBody, _ := json.Marshal(model.LabelLayoutPreset{Name: "Compact", LabelLayout: layout})
	createReq, _ := http.NewRequest("POST", "/api/v1/label-layout-presets", bytes.NewReader(createBody))
	createReq.Header.Set("Content-Type", "application/json")
	createResp, err := srv.App().Test(createReq)
	if err != nil || createResp.StatusCode != http.StatusOK {
		t.Fatalf("create preset failed: response=%v error=%v", createResp, err)
	}
	var created struct {
		ID int64 `json:"id"`
	}
	if err := json.NewDecoder(createResp.Body).Decode(&created); err != nil {
		t.Fatalf("failed to decode create response: %v", err)
	}

	getReq, _ := http.NewRequest("GET", "/api/v1/label-layout-presets", nil)
	getResp, err := srv.App().Test(getReq)
	if err != nil || getResp.StatusCode != http.StatusOK {
		t.Fatalf("get presets failed: response=%v error=%v", getResp, err)
	}
	var listed struct {
		Presets []model.LabelLayoutPreset `json:"presets"`
	}
	if err := json.NewDecoder(getResp.Body).Decode(&listed); err != nil || len(listed.Presets) != 1 || listed.Presets[0].LabelLayout != layout {
		t.Fatalf("stored layout preset mismatch: %+v error=%v", listed, err)
	}

	updateBody, _ := json.Marshal(model.LabelLayoutPreset{Name: "Compact Updated", LabelLayout: `[]`})
	updateReq, _ := http.NewRequest("PUT", fmt.Sprintf("/api/v1/label-layout-presets/%d", created.ID), bytes.NewReader(updateBody))
	updateReq.Header.Set("Content-Type", "application/json")
	updateResp, err := srv.App().Test(updateReq)
	if err != nil || updateResp.StatusCode != http.StatusOK {
		t.Fatalf("update preset failed: response=%v error=%v", updateResp, err)
	}

	deleteReq, _ := http.NewRequest("DELETE", fmt.Sprintf("/api/v1/label-layout-presets/%d", created.ID), nil)
	deleteResp, err := srv.App().Test(deleteReq)
	if err != nil || deleteResp.StatusCode != http.StatusOK {
		t.Fatalf("delete preset failed: response=%v error=%v", deleteResp, err)
	}
}

func TestDashboardDateRangeEndpoints(t *testing.T) {
	srv, store, _ := setupTestServer(t)
	if _, err := store.DB().Exec("UPDATE sync_status_snapshots SET snapshot_date = '2026-01-02'"); err != nil {
		t.Fatalf("failed to set deterministic snapshot date: %v", err)
	}
	for _, path := range []string{
		"/api/v1/dashboard/summary?from=2026-01-02&to=2026-01-02",
		"/api/v1/dashboard/status-trend?from=2026-01-02&to=2026-01-02",
	} {
		resp, err := srv.App().Test(httptest.NewRequest(http.MethodGet, path, nil))
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("%s failed: response=%v error=%v", path, resp, err)
		}
		resp.Body.Close()
	}
	resp, err := srv.App().Test(httptest.NewRequest(http.MethodGet, "/api/v1/dashboard/summary?from=2026-01-02&to=2026-01-02", nil))
	if err != nil {
		t.Fatal(err)
	}
	var summary storage.DashboardSummary
	if err := json.NewDecoder(resp.Body).Decode(&summary); err != nil {
		resp.Body.Close()
		t.Fatalf("failed to decode summary: %v", err)
	}
	resp.Body.Close()
	if summary.TotalOrders != 2 || summary.TotalItems != 2 || len(summary.DailyOrders) != 1 || summary.DailyOrders[0].Count != 2 {
		t.Fatalf("unexpected dashboard summary: %+v", summary)
	}
	trendResp, err := srv.App().Test(httptest.NewRequest(http.MethodGet, "/api/v1/dashboard/status-trend?from=2026-01-02&to=2026-01-02", nil))
	if err != nil {
		t.Fatal(err)
	}
	var trend api.DashboardTrendResponse
	if err := json.NewDecoder(trendResp.Body).Decode(&trend); err != nil {
		trendResp.Body.Close()
		t.Fatalf("failed to decode status trend: %v", err)
	}
	trendResp.Body.Close()
	if len(trend.Points) != 1 || trend.Points[0].StatusCounts["SELESAI"] != 2 {
		t.Fatalf("unexpected status trend: %+v", trend)
	}
	for _, path := range []string{
		"/api/v1/dashboard/summary?from=2026-01-02",
		"/api/v1/dashboard/status-trend?from=2026-01-02",
		"/api/v1/dashboard/pressure?from=2026-01-02",
		"/api/v1/dashboard/pressure?to=2026-01-02",
		"/api/v1/dashboard/pressure",
		"/api/v1/dashboard/summary?from=2026-02-02&to=2026-01-02",
		"/api/v1/dashboard/status-trend?from=2026-02-02&to=2026-01-02",
		"/api/v1/dashboard/pressure?from=2026-02-02&to=2026-01-02",
		"/api/v1/dashboard/summary?from=2026-02-30&to=2026-03-01",
		"/api/v1/dashboard/pressure?from=2026-02-30&to=2026-03-01",
	} {
		badResp, err := srv.App().Test(httptest.NewRequest(http.MethodGet, path, nil))
		if err != nil || badResp.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400 for %s, got response=%v error=%v", path, badResp, err)
		}
		badResp.Body.Close()
	}
	ordersResp, err := srv.App().Test(httptest.NewRequest(http.MethodGet, "/api/v1/orders?from=2026-01-02", nil))
	if err != nil || ordersResp.StatusCode != http.StatusOK {
		t.Fatalf("one-sided order bounds should remain valid: response=%v error=%v", ordersResp, err)
	}
	ordersResp.Body.Close()
	boundedOrders, err := srv.App().Test(httptest.NewRequest(http.MethodGet, "/api/v1/orders?from=2026-01-02&to=2026-01-02", nil))
	if err != nil || boundedOrders.StatusCode != http.StatusOK {
		t.Fatalf("bounded order query failed: response=%v error=%v", boundedOrders, err)
	}
	var orderList api.OrdersResponse
	if err := json.NewDecoder(boundedOrders.Body).Decode(&orderList); err != nil {
		boundedOrders.Body.Close()
		t.Fatal(err)
	}
	boundedOrders.Body.Close()
	if orderList.Total != 2 {
		t.Fatalf("inclusive order date bounds should return both matching orders, got %d", orderList.Total)
	}
	outsideOrders, err := srv.App().Test(httptest.NewRequest(http.MethodGet, "/api/v1/orders?from=2026-02-01&to=2026-02-02", nil))
	if err != nil || outsideOrders.StatusCode != http.StatusOK {
		t.Fatalf("non-matching order query failed: response=%v error=%v", outsideOrders, err)
	}
	var outsideList api.OrdersResponse
	if err := json.NewDecoder(outsideOrders.Body).Decode(&outsideList); err != nil {
		outsideOrders.Body.Close()
		t.Fatal(err)
	}
	outsideOrders.Body.Close()
	if outsideList.Total != 0 {
		t.Fatalf("expected no orders outside the order date range, got %d", outsideList.Total)
	}
	for _, query := range []string{"from=2026-02-30", "from=2026-02-02&to=2026-01-02"} {
		badResp, err := srv.App().Test(httptest.NewRequest(http.MethodGet, "/api/v1/orders?"+query, nil))
		if err != nil || badResp.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400 for order range %q, got response=%v error=%v", query, badResp, err)
		}
		badResp.Body.Close()
	}
}

func TestDashboardStatusChangesAPI(t *testing.T) {
	srv, store, _ := setupTestServer(t)
	ctx := context.Background()
	date := time.Now().In(time.FixedZone("WITA", 8*60*60)).Format("2006-01-02")
	orderDate := model.ParseDate("02/01/2026")
	items := []model.NormalizedItem{{RowIndex: 2, Tanggal: orderDate, Customer: "Clinic A", NamaBarang: "Item", Jumlah: "1", StatusOrder: "PROSES"}}
	orders := []model.Order{{ID: "ORD-1", Tanggal: orderDate, Customer: "Clinic A", Items: []model.OrderItem{{RowIndex: 2, NamaBarang: "Item", Jumlah: "1", StatusOrder: "PROSES"}}}}
	if err := store.SyncMirror(ctx, items, orders); err != nil {
		t.Fatal(err)
	}
	request := func(path string) (*http.Response, error) {
		return srv.App().Test(httptest.NewRequest(http.MethodGet, path, nil))
	}
	resp, err := request("/api/v1/dashboard/status-changes?from=" + date + "&to=" + date)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("status changes request failed: response=%v error=%v", resp, err)
	}
	var body struct {
		Points []storage.OrderStatusChangePoint `json:"points"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		resp.Body.Close()
		t.Fatal(err)
	}
	resp.Body.Close()
	if len(body.Points) != 1 || body.Points[0].Date != date || body.Points[0].EnteredStatusCounts["PROSES"] != 1 {
		t.Fatalf("unexpected status changes response: %+v", body)
	}
	empty, err := request("/api/v1/dashboard/status-changes?from=2000-01-01&to=2000-01-02")
	if err != nil || empty.StatusCode != http.StatusOK {
		t.Fatalf("empty range failed: response=%v error=%v", empty, err)
	}
	var emptyBody struct {
		Points []storage.OrderStatusChangePoint `json:"points"`
	}
	if err := json.NewDecoder(empty.Body).Decode(&emptyBody); err != nil {
		empty.Body.Close()
		t.Fatal(err)
	}
	empty.Body.Close()
	if len(emptyBody.Points) != 0 {
		t.Fatalf("expected no pre-tracking points, got %+v", emptyBody)
	}
	for _, path := range []string{"/api/v1/dashboard/status-changes?from=2026-01-01", "/api/v1/dashboard/status-changes", "/api/v1/dashboard/status-changes?from=2026-02-02&to=2026-02-01", "/api/v1/dashboard/status-changes?from=2026-02-30&to=2026-03-01"} {
		bad, err := request(path)
		if err != nil || bad.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400 for %s, response=%v error=%v", path, bad, err)
		}
		bad.Body.Close()
	}
}

func TestBarcodePresetSettingsAPI(t *testing.T) {
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("teststorage.OpenSQLite failed: %v", err)
	}
	defer store.Close()
	srv := api.New(api.Config{Store: store})
	post := func(payload string) *http.Response {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/page-designs", strings.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		resp, requestErr := srv.App().Test(req)
		if requestErr != nil {
			t.Fatalf("POST request failed: %v", requestErr)
		}
		return resp
	}
	base := `"name":"Preset","paper":"A5","paper_width_mm":148,"paper_height_mm":210,"label_width_mm":70,"label_height_mm":30,"cols":2,"rows":5,"gap_x_mm":3,"gap_y_mm":4,"margin_top_mm":6,"margin_left_mm":7,"is_audit_sheet":true`
	createdResp := post("{" + base + `,"settings":{"symbology":"CODE39","barcode_height":"large","font_size":"small","qty_mode":"single","skip_count":3,"show_screen_border":false,"zoom":1.25}}`)
	if createdResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(createdResp.Body)
		t.Fatalf("POST with settings failed: %d %s", createdResp.StatusCode, body)
	}
	var created struct {
		ID int64 `json:"id"`
	}
	if err := json.NewDecoder(createdResp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	createdResp.Body.Close()
	get := func() []model.PageDesign {
		resp, err := srv.App().Test(httptest.NewRequest(http.MethodGet, "/api/v1/page-designs", nil))
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("GET failed: response=%v error=%v", resp, err)
		}
		defer resp.Body.Close()
		var result struct {
			Designs []model.PageDesign `json:"designs"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		return result.Designs
	}
	designs := get()
	if len(designs) != 1 || designs[0].Settings == nil || designs[0].Settings.Symbology != "CODE39" || designs[0].Settings.BarcodeHeight != "large" || designs[0].Settings.FontSize != "small" || designs[0].Settings.QtyMode != "single" || *designs[0].Settings.SkipCount != 3 || *designs[0].Settings.ShowScreenBorder || *designs[0].Settings.Zoom != 1.25 {
		t.Fatalf("GET lost complete saved settings: %+v", designs)
	}
	update := "{" + base + `,"name":"Updated","settings":{"symbology":"EAN13","barcode_height":"compact","font_size":"large","qty_mode":"multiply","skip_count":0,"show_screen_border":true,"zoom":0.75}}`
	put := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/v1/page-designs/%d", created.ID), strings.NewReader(update))
	put.Header.Set("Content-Type", "application/json")
	putResp, err := srv.App().Test(put)
	if err != nil || putResp.StatusCode != http.StatusOK {
		t.Fatalf("PUT failed: response=%v error=%v", putResp, err)
	}
	putResp.Body.Close()
	updated := get()[0].Settings
	if updated == nil || updated.Symbology != "EAN13" || updated.BarcodeHeight != "compact" || updated.FontSize != "large" || updated.QtyMode != "multiply" || *updated.SkipCount != 0 || !*updated.ShowScreenBorder || *updated.Zoom != 0.75 {
		t.Fatalf("PUT settings did not round-trip: %+v", updated)
	}
	legacyResp := post("{" + base + `,"name":"Legacy"}`)
	if legacyResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(legacyResp.Body)
		t.Fatalf("legacy settings omission failed: %d %s", legacyResp.StatusCode, body)
	}
	var legacyCreated struct {
		ID int64 `json:"id"`
	}
	if err := json.NewDecoder(legacyResp.Body).Decode(&legacyCreated); err != nil {
		t.Fatal(err)
	}
	legacyResp.Body.Close()
	legacyDesigns := get()
	var legacySettings *model.BarcodePresetSettings
	for _, design := range legacyDesigns {
		if design.ID == legacyCreated.ID {
			legacySettings = design.Settings
		}
	}
	if legacySettings == nil || legacySettings.Symbology != "CODE128" || legacySettings.BarcodeHeight != "medium" || legacySettings.FontSize != "medium" || legacySettings.QtyMode != "multiply" || *legacySettings.SkipCount != 0 || !*legacySettings.ShowScreenBorder || *legacySettings.Zoom != 1 {
		t.Fatalf("omitted settings did not use documented defaults: %+v", legacySettings)
	}
	for _, settings := range []string{
		`{"symbology":"BAD","barcode_height":"medium","font_size":"medium","qty_mode":"multiply","skip_count":0,"show_screen_border":true,"zoom":1}`,
		`{"symbology":"CODE128","barcode_height":"medium","font_size":"medium","qty_mode":"multiply","skip_count":51,"show_screen_border":true,"zoom":1}`,
		`{"symbology":"CODE128","barcode_height":"medium","font_size":"medium","qty_mode":"multiply","skip_count":0,"show_screen_border":true,"zoom":2}`,
		`{"symbology":"CODE128","barcode_height":"medium","font_size":"medium","qty_mode":"multiply","skip_count":0,"show_screen_border":true}`,
	} {
		bad := post("{" + base + `,"settings":` + settings + `}`)
		if bad.StatusCode != http.StatusBadRequest {
			body, _ := io.ReadAll(bad.Body)
			t.Errorf("expected invalid settings 400, got %d: %s", bad.StatusCode, body)
		}
		bad.Body.Close()
	}
	if _, err := store.DB().Exec("UPDATE page_designs SET settings_json = '{bad json' WHERE id = ?", legacyCreated.ID); err != nil {
		t.Fatal(err)
	}
	malformedResp, err := srv.App().Test(httptest.NewRequest(http.MethodGet, "/api/v1/page-designs", nil))
	if err != nil || malformedResp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("expected malformed stored settings to return 500, got response=%v error=%v", malformedResp, err)
	}
	malformedResp.Body.Close()
}

func TestDashboardOperationsAPI(t *testing.T) {
	// 1. Unauthenticated server with empty DB
	srv, store, _ := setupTestServer(t)
	ctx := context.Background()

	emptyResp, err := srv.App().Test(httptest.NewRequest(http.MethodGet, "/api/v1/dashboard/operations", nil))
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer emptyResp.Body.Close()
	if emptyResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on empty DB, got %d", emptyResp.StatusCode)
	}
	var emptyOps storage.DashboardOperations
	if err := json.NewDecoder(emptyResp.Body).Decode(&emptyOps); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if emptyOps.ActiveBacklogOrders != 0 || emptyOps.ShelfReadyItems != 0 || emptyOps.ActiveRuns != 0 {
		t.Fatalf("expected all zeros on empty DB, got %+v", emptyOps)
	}

	// 2. Seed data
	orders := []model.Order{
		{
			ID:          "ORD-OP-1",
			OrderNumber: "ORD-OP-1",
			Customer:    "RS Alpha",
			Items: []model.OrderItem{
				{RowIndex: 1, NamaBarang: "Syringe", Jumlah: "10", BelumTerkirim: "10", StatusOrder: "BELUM SELESAI", StatusBarang: "STOK GUDANG"},
				{RowIndex: 2, NamaBarang: "Needle", Jumlah: "10", BelumTerkirim: "0", StatusOrder: "BELUM SELESAI", StatusBarang: "STOK GUDANG"},
			},
		},
		{
			ID:          "ORD-OP-2",
			OrderNumber: "ORD-OP-2",
			Customer:    "RS Beta",
			Items: []model.OrderItem{
				{RowIndex: 3, NamaBarang: "Catheter", Jumlah: "5", BelumTerkirim: "5", StatusOrder: "PROSES", StatusBarang: "STOK GUDANG"},
				{RowIndex: 4, NamaBarang: "Gauze", Jumlah: "10", BelumTerkirim: "10", StatusOrder: "SELESAI", StatusBarang: "STOK GUDANG"},
				{RowIndex: 6, NamaBarang: "Blood Bag", Jumlah: "4", BelumTerkirim: "4", StatusOrder: "PENDING", StatusBarang: "STOK GUDANG"},
			},
		},
		{
			ID:          "ORD-OP-3",
			OrderNumber: "ORD-OP-3",
			Customer:    "RS Gamma",
			Items: []model.OrderItem{
				{RowIndex: 5, NamaBarang: "Mask", Jumlah: "10", BelumTerkirim: "10", StatusOrder: "BATAL", StatusBarang: "STOK GUDANG"},
			},
		},
	}
	var items []model.NormalizedItem
	for _, o := range orders {
		for _, it := range o.Items {
			items = append(items, model.NormalizedItem{
				RowIndex:      it.RowIndex,
				OrderID:       o.ID,
				OrderNumber:   o.OrderNumber,
				Customer:      o.Customer,
				NamaBarang:    it.NamaBarang,
				Jumlah:        it.Jumlah,
				BelumTerkirim: it.BelumTerkirim,
				StatusOrder:   it.StatusOrder,
				StatusBarang:  it.StatusBarang,
			})
		}
	}
	if err := store.SyncMirror(ctx, items, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	runs := []model.DeliveryRun{
		{Title: "Run 1", DriverName: "Driver A", DeliveryDate: "2026-01-01", Status: "PLANNED"},
		{Title: "Run 2", DriverName: "Driver B", DeliveryDate: "2026-01-02", Status: "PICKING"},
		{Title: "Run 3", DriverName: "Driver C", DeliveryDate: "2026-01-03", Status: "READY"},
		{Title: "Run 4", DriverName: "Driver D", DeliveryDate: "2026-01-04", Status: "DISPATCHED"},
		{Title: "Run 5", DriverName: "Driver E", DeliveryDate: "2026-01-05", Status: "COMPLETED"},
	}
	for _, r := range runs {
		if _, err := store.CreateDeliveryRun(ctx, r); err != nil {
			t.Fatalf("CreateDeliveryRun failed: %v", err)
		}
	}

	// 3. Query seeded dashboard operations
	resp, err := srv.App().Test(httptest.NewRequest(http.MethodGet, "/api/v1/dashboard/operations", nil))
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	var ops storage.DashboardOperations
	if err := json.NewDecoder(resp.Body).Decode(&ops); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if ops.ActiveBacklogOrders != 1 {
		t.Errorf("expected 1 active backlog order, got %d", ops.ActiveBacklogOrders)
	}
	if ops.ShelfReadyItems != 2 {
		t.Errorf("expected 2 shelf ready items, got %d", ops.ShelfReadyItems)
	}
	if ops.ActiveRuns != 4 {
		t.Errorf("expected 4 active runs, got %d", ops.ActiveRuns)
	}

	// 4. Query /api/v1/items?ready_to_dispatch=true
	itemsResp, err := srv.App().Test(httptest.NewRequest(http.MethodGet, "/api/v1/items?ready_to_dispatch=true", nil))
	if err != nil {
		t.Fatalf("GET /api/v1/items?ready_to_dispatch=true failed: %v", err)
	}
	defer itemsResp.Body.Close()
	if itemsResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", itemsResp.StatusCode)
	}
	var itemsResult struct {
		Total int                    `json:"total"`
		Items []model.NormalizedItem `json:"items"`
	}
	if err := json.NewDecoder(itemsResp.Body).Decode(&itemsResult); err != nil {
		t.Fatalf("decode items failed: %v", err)
	}
	if itemsResult.Total != ops.ShelfReadyItems || len(itemsResult.Items) != ops.ShelfReadyItems {
		t.Errorf("expected %d items from ready_to_dispatch=true, got total=%d, len=%d", ops.ShelfReadyItems, itemsResult.Total, len(itemsResult.Items))
	}

	// 5. Query /api/v1/items/export?ready_to_dispatch=true
	exportResp, err := srv.App().Test(httptest.NewRequest(http.MethodGet, "/api/v1/items/export?ready_to_dispatch=true", nil))
	if err != nil {
		t.Fatalf("GET /api/v1/items/export?ready_to_dispatch=true failed: %v", err)
	}
	defer exportResp.Body.Close()
	if exportResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for export, got %d", exportResp.StatusCode)
	}
	csvBody, _ := io.ReadAll(exportResp.Body)
	csvStr := string(csvBody)
	if !strings.Contains(csvStr, "Syringe") || !strings.Contains(csvStr, "Catheter") {
		t.Errorf("export missing expected ready items: %s", csvStr)
	}
	if strings.Contains(csvStr, "Gauze") || strings.Contains(csvStr, "Mask") || strings.Contains(csvStr, "Blood Bag") {
		t.Errorf("export unexpectedly contains excluded items: %s", csvStr)
	}

	// 6. Authorization with dashboard:read.
	jwtSecret := "test-secret"
	authCfg := &config.Config{
		GoogleClientID: "test-client-id",
		JWTSecret:      jwtSecret,
	}
	authSrv, authStore, _ := setupTestServer(t, authCfg)
	grantDefaultUser(t, authStore, model.PermDashboardRead)

	guestUser, _ := authStore.UpsertUser(ctx, "guest@example.com", "Guest", "")
	normalUser, _ := authStore.UpsertUser(ctx, "user@example.com", "User", "")
	adminUser, _ := authStore.UpsertUser(ctx, "admin@example.com", "Admin", "")
	if err := authStore.AssignUserRole(ctx, storage.AccessContext{AuthDisabled: true}, normalUser.Email, 2); err != nil {
		t.Fatal(err)
	}
	if err := authStore.AssignUserRole(ctx, storage.AccessContext{AuthDisabled: true}, adminUser.Email, 3); err != nil {
		t.Fatal(err)
	}
	normalUser.Role = string(model.RoleUser)
	adminUser.Role = string(model.RoleAdmin)
	guestToken, _ := auth.GenerateToken(jwtSecret, guestUser, nil)
	userToken, _ := auth.GenerateToken(jwtSecret, normalUser, nil)
	adminToken, _ := auth.GenerateToken(jwtSecret, adminUser, nil)

	// Guest gets 403
	reqGuest := httptest.NewRequest(http.MethodGet, "/api/v1/dashboard/operations", nil)
	reqGuest.AddCookie(&http.Cookie{Name: "warehouse_session", Value: guestToken})
	respGuest, err := authSrv.App().Test(reqGuest)
	if err != nil {
		t.Fatalf("guest request failed: %v", err)
	}
	defer respGuest.Body.Close()
	if respGuest.StatusCode != http.StatusForbidden {
		t.Errorf("expected 403 for guest on dashboard operations, got %d", respGuest.StatusCode)
	}

	// User gets 200
	reqUser := httptest.NewRequest(http.MethodGet, "/api/v1/dashboard/operations", nil)
	reqUser.AddCookie(&http.Cookie{Name: "warehouse_session", Value: userToken})
	respUser, err := authSrv.App().Test(reqUser)
	if err != nil {
		t.Fatalf("user request failed: %v", err)
	}
	defer respUser.Body.Close()
	if respUser.StatusCode != http.StatusOK {
		t.Errorf("expected 200 for user on dashboard operations, got %d", respUser.StatusCode)
	}

	// Admin gets 200
	reqAdmin := httptest.NewRequest(http.MethodGet, "/api/v1/dashboard/operations", nil)
	reqAdmin.AddCookie(&http.Cookie{Name: "warehouse_session", Value: adminToken})
	respAdmin, err := authSrv.App().Test(reqAdmin)
	if err != nil {
		t.Fatalf("admin request failed: %v", err)
	}
	defer respAdmin.Body.Close()
	if respAdmin.StatusCode != http.StatusOK {
		t.Errorf("expected 200 for admin on dashboard operations, got %d", respAdmin.StatusCode)
	}
}

func TestDashboardPressureAPI(t *testing.T) {
	srv, store, _ := setupTestServer(t)
	ctx := context.Background()

	// 1. Unseeded / empty response structure verification
	emptyResp, err := srv.App().Test(httptest.NewRequest(http.MethodGet, "/api/v1/dashboard/pressure?from=2026-10-01&to=2026-10-02", nil))
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer emptyResp.Body.Close()

	if emptyResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", emptyResp.StatusCode)
	}

	bodyBytes, err := io.ReadAll(emptyResp.Body)
	if err != nil {
		t.Fatalf("failed to read body: %v", err)
	}
	rawJSON := string(bodyBytes)
	if !strings.Contains(rawJSON, `"areas":[]`) {
		t.Errorf("expected areas:[] in JSON, got %s", rawJSON)
	}
	if !strings.Contains(rawJSON, `"customers":[]`) {
		t.Errorf("expected customers:[] in JSON, got %s", rawJSON)
	}
	if !strings.Contains(rawJSON, `"average_lead_time":null`) {
		t.Errorf("expected average_lead_time:null in JSON, got %s", rawJSON)
	}
	if !strings.Contains(rawJSON, `"completed_items":0`) {
		t.Errorf("expected completed_items:0 in JSON, got %s", rawJSON)
	}

	var emptyPressure storage.DashboardPressure
	if err := json.Unmarshal(bodyBytes, &emptyPressure); err != nil {
		t.Fatalf("failed to unmarshal JSON: %v", err)
	}
	if len(emptyPressure.Areas) != 0 || len(emptyPressure.Customers) != 0 || emptyPressure.AverageLeadTime != nil || emptyPressure.CompletedItems != 0 {
		t.Errorf("unexpected empty pressure struct: %+v", emptyPressure)
	}

	// 2. Seed orders and items within range
	date := func(s string) time.Time {
		d, _ := time.Parse("2006-01-02", s)
		return d
	}

	orders := []model.Order{
		{
			ID: "ORD-P-1", OrderNumber: "ORD-P-1", Tanggal: date("2026-10-01"), Customer: "RSUD Praya", Area: "Lombok Tengah",
			Items: []model.OrderItem{
				{RowIndex: 1, NamaBarang: "Spuit 3cc", StatusOrder: "BELUM SELESAI"},
				{RowIndex: 2, NamaBarang: "Spuit 5cc", StatusOrder: "PENDING"},
			},
		},
		{
			ID: "ORD-P-2", OrderNumber: "ORD-P-2", Tanggal: date("2026-10-01"), Customer: "RS Mataram", Area: "Mataram",
			Items: []model.OrderItem{
				{RowIndex: 3, NamaBarang: "Yellowtip", StatusOrder: "SELESAI", LeadTimePengiriman: "3.0"},
				{RowIndex: 4, NamaBarang: "Bluetip", StatusOrder: "SELESAI", LeadTimePengiriman: "5.0"},
			},
		},
	}
	if err := store.SyncMirror(ctx, nil, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	popResp, err := srv.App().Test(httptest.NewRequest(http.MethodGet, "/api/v1/dashboard/pressure?from=2026-10-01&to=2026-10-01", nil))
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer popResp.Body.Close()

	if popResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", popResp.StatusCode)
	}

	var pressure storage.DashboardPressure
	if err := json.NewDecoder(popResp.Body).Decode(&pressure); err != nil {
		t.Fatalf("failed to decode populated response: %v", err)
	}

	if len(pressure.Areas) != 1 || pressure.Areas[0].Name != "Lombok Tengah" || pressure.Areas[0].UnfinishedItems != 1 || pressure.Areas[0].PendingItems != 1 {
		t.Errorf("unexpected populated areas: %+v", pressure.Areas)
	}
	if len(pressure.Customers) != 1 || pressure.Customers[0].Name != "RSUD Praya" || pressure.Customers[0].Area != "Lombok Tengah" || pressure.Customers[0].UnfinishedItems != 1 || pressure.Customers[0].PendingItems != 1 {
		t.Errorf("unexpected populated customers: %+v", pressure.Customers)
	}
	if pressure.CompletedItems != 2 {
		t.Errorf("expected completed_items=2, got %d", pressure.CompletedItems)
	}
	if pressure.AverageLeadTime == nil || *pressure.AverageLeadTime != 4.0 {
		t.Errorf("expected average_lead_time=4.0, got %v", pressure.AverageLeadTime)
	}

	// 3. Authorization with dashboard:read.
	jwtSecret := "pressure-jwt-secret"
	authCfg := &config.Config{
		GoogleClientID: "test-client-id",
		JWTSecret:      jwtSecret,
	}
	authSrv, authStore, _ := setupTestServer(t, authCfg)
	grantDefaultUser(t, authStore, model.PermDashboardRead)

	guestUser, _ := authStore.UpsertUser(ctx, "guest@example.com", "Guest", "")
	normalUser, _ := authStore.UpsertUser(ctx, "user@example.com", "User", "")
	adminUser, _ := authStore.UpsertUser(ctx, "admin@example.com", "Admin", "")
	if err := authStore.AssignUserRole(ctx, storage.AccessContext{AuthDisabled: true}, normalUser.Email, 2); err != nil {
		t.Fatal(err)
	}
	if err := authStore.AssignUserRole(ctx, storage.AccessContext{AuthDisabled: true}, adminUser.Email, 3); err != nil {
		t.Fatal(err)
	}
	normalUser.Role = string(model.RoleUser)
	adminUser.Role = string(model.RoleAdmin)
	guestToken, _ := auth.GenerateToken(jwtSecret, guestUser, nil)
	userToken, _ := auth.GenerateToken(jwtSecret, normalUser, nil)
	adminToken, _ := auth.GenerateToken(jwtSecret, adminUser, nil)

	// Guest gets 403
	reqGuest := httptest.NewRequest(http.MethodGet, "/api/v1/dashboard/pressure?from=2026-10-01&to=2026-10-01", nil)
	reqGuest.AddCookie(&http.Cookie{Name: "warehouse_session", Value: guestToken})
	respGuest, err := authSrv.App().Test(reqGuest)
	if err != nil {
		t.Fatalf("guest request failed: %v", err)
	}
	defer respGuest.Body.Close()
	if respGuest.StatusCode != http.StatusForbidden {
		t.Errorf("expected 403 for guest on dashboard pressure, got %d", respGuest.StatusCode)
	}

	// User gets 200
	reqUser := httptest.NewRequest(http.MethodGet, "/api/v1/dashboard/pressure?from=2026-10-01&to=2026-10-01", nil)
	reqUser.AddCookie(&http.Cookie{Name: "warehouse_session", Value: userToken})
	respUser, err := authSrv.App().Test(reqUser)
	if err != nil {
		t.Fatalf("user request failed: %v", err)
	}
	defer respUser.Body.Close()
	if respUser.StatusCode != http.StatusOK {
		t.Errorf("expected 200 for user on dashboard pressure, got %d", respUser.StatusCode)
	}

	// Admin gets 200
	reqAdmin := httptest.NewRequest(http.MethodGet, "/api/v1/dashboard/pressure?from=2026-10-01&to=2026-10-01", nil)
	reqAdmin.AddCookie(&http.Cookie{Name: "warehouse_session", Value: adminToken})
	respAdmin, err := authSrv.App().Test(reqAdmin)
	if err != nil {
		t.Fatalf("admin request failed: %v", err)
	}
	defer respAdmin.Body.Close()
	if respAdmin.StatusCode != http.StatusOK {
		t.Errorf("expected 200 for admin on dashboard pressure, got %d", respAdmin.StatusCode)
	}
}

func TestDataloggerEndpoints(t *testing.T) {
	srv, _, _ := setupTestServer(t)

	// 1. Create two sessions via POST /api/v1/datalogger/sessions
	payload1 := `{
		"name": "Vaccine Fridge #1",
		"device_model": "Elitech RC-51H",
		"serial_number": "SN-001",
		"records": [
			{"timestamp": "2026-05-01T08:00:00Z", "temperature": 4.2, "humidity": 52.0, "flags": "—"},
			{"timestamp": "2026-05-01T08:15:00Z", "temperature": 4.6, "humidity": 53.1, "flags": "—"},
			{"timestamp": "2026-05-01T08:30:00Z", "temperature": 3.9, "humidity": null, "flags": "M"}
		]
	}`
	req1 := httptest.NewRequest(http.MethodPost, "/api/v1/datalogger/sessions", strings.NewReader(payload1))
	req1.Header.Set("Content-Type", "application/json")
	resp1, err := srv.App().Test(req1)
	if err != nil {
		t.Fatalf("POST session 1 failed: %v", err)
	}
	defer resp1.Body.Close()
	if resp1.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp1.Body)
		t.Fatalf("expected 200 creating session 1, got %d: %s", resp1.StatusCode, string(bodyBytes))
	}
	var createOut1 struct {
		Session model.DataloggerSession `json:"session"`
	}
	if err := json.NewDecoder(resp1.Body).Decode(&createOut1); err != nil {
		t.Fatalf("decode create response 1: %v", err)
	}
	s1 := createOut1.Session
	if s1.ID <= 0 || s1.SerialNumber != "SN-001" || s1.RecordCount != 3 || !s1.HasHumidity || s1.TempMin != 3.9 || s1.TempMax != 4.6 {
		t.Fatalf("unexpected created session 1: %+v", s1)
	}

	payload2 := `{
		"name": "Cold Box #2",
		"device_model": "Elitech RC-5+",
		"serial_number": "SN-002",
		"records": [
			{"timestamp": "2026-05-01T08:05:00Z", "temperature": 5.1, "humidity": null, "flags": "—"}
		]
	}`
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/datalogger/sessions", strings.NewReader(payload2))
	req2.Header.Set("Content-Type", "application/json")
	resp2, err := srv.App().Test(req2)
	if err != nil {
		t.Fatalf("POST session 2 failed: %v", err)
	}
	defer resp2.Body.Close()
	var createOut2 struct {
		Session model.DataloggerSession `json:"session"`
	}
	if err := json.NewDecoder(resp2.Body).Decode(&createOut2); err != nil {
		t.Fatalf("decode create response 2: %v", err)
	}
	s2 := createOut2.Session

	// 2. GET /api/v1/datalogger/sessions lists both
	reqList := httptest.NewRequest(http.MethodGet, "/api/v1/datalogger/sessions", nil)
	respList, err := srv.App().Test(reqList)
	if err != nil {
		t.Fatalf("GET sessions failed: %v", err)
	}
	defer respList.Body.Close()
	if respList.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 listing sessions, got %d", respList.StatusCode)
	}
	var listOut struct {
		Sessions []model.DataloggerSession `json:"sessions"`
	}
	if err := json.NewDecoder(respList.Body).Decode(&listOut); err != nil {
		t.Fatalf("decode list response: %v", err)
	}
	if len(listOut.Sessions) != 2 {
		t.Fatalf("expected 2 sessions, got %d", len(listOut.Sessions))
	}
	foundS1 := false
	for _, listed := range listOut.Sessions {
		if listed.ID == s1.ID {
			foundS1 = true
			if listed.SerialNumber != "SN-001" {
				t.Errorf("expected listed s1 SerialNumber=SN-001, got %q", listed.SerialNumber)
			}
		}
	}
	if !foundS1 {
		t.Fatalf("s1 not found in listed sessions: %+v", listOut.Sessions)
	}

	// 3. GET /api/v1/datalogger/sessions/{id}/records
	reqRecs := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/datalogger/sessions/%d/records", s1.ID), nil)
	respRecs, err := srv.App().Test(reqRecs)
	if err != nil {
		t.Fatalf("GET records failed: %v", err)
	}
	defer respRecs.Body.Close()
	if respRecs.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 getting records, got %d", respRecs.StatusCode)
	}
	var recsOut struct {
		Records []model.DataloggerRecord `json:"records"`
	}
	if err := json.NewDecoder(respRecs.Body).Decode(&recsOut); err != nil {
		t.Fatalf("decode records response: %v", err)
	}
	if len(recsOut.Records) != 3 {
		t.Fatalf("expected 3 records, got %d", len(recsOut.Records))
	}
	if recsOut.Records[2].Flags != "M" {
		t.Errorf("expected record[2] Flags='M', got %q", recsOut.Records[2].Flags)
	}

	// 4. POST /api/v1/datalogger/records/batch
	batchBody := fmt.Sprintf(`{"session_ids": [%d, %d]}`, s1.ID, s2.ID)
	reqBatch := httptest.NewRequest(http.MethodPost, "/api/v1/datalogger/records/batch", strings.NewReader(batchBody))
	reqBatch.Header.Set("Content-Type", "application/json")
	respBatch, err := srv.App().Test(reqBatch)
	if err != nil {
		t.Fatalf("POST batch failed: %v", err)
	}
	defer respBatch.Body.Close()
	if respBatch.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on batch records, got %d", respBatch.StatusCode)
	}
	var batchOut struct {
		Records map[string][]model.DataloggerRecord `json:"records"`
	}
	if err := json.NewDecoder(respBatch.Body).Decode(&batchOut); err != nil {
		t.Fatalf("decode batch response: %v", err)
	}
	s1Batch := batchOut.Records[fmt.Sprintf("%d", s1.ID)]
	if len(s1Batch) != 3 || len(batchOut.Records[fmt.Sprintf("%d", s2.ID)]) != 1 {
		t.Fatalf("unexpected batch records map: %+v", batchOut.Records)
	}
	if s1Batch[2].Flags != "M" {
		t.Errorf("expected batch record[2] Flags='M', got %q", s1Batch[2].Flags)
	}

	// 5. PUT /api/v1/datalogger/sessions/{id}/name
	reqRename := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/v1/datalogger/sessions/%d/name", s1.ID), strings.NewReader(`{"name": "Vaccine Fridge #1 (Verified)"}`))
	reqRename.Header.Set("Content-Type", "application/json")
	respRename, err := srv.App().Test(reqRename)
	if err != nil {
		t.Fatalf("PUT rename failed: %v", err)
	}
	defer respRename.Body.Close()
	if respRename.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on rename, got %d", respRename.StatusCode)
	}

	reqGet1 := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/datalogger/sessions/%d", s1.ID), nil)
	respGet1, err := srv.App().Test(reqGet1)
	if err != nil {
		t.Fatalf("GET session 1 failed: %v", err)
	}
	defer respGet1.Body.Close()
	var getOut1 struct {
		Session model.DataloggerSession `json:"session"`
	}
	if err := json.NewDecoder(respGet1.Body).Decode(&getOut1); err != nil {
		t.Fatalf("decode get session 1: %v", err)
	}
	if getOut1.Session.Name != "Vaccine Fridge #1 (Verified)" || getOut1.Session.SerialNumber != "SN-001" {
		t.Errorf("expected renamed session with SerialNumber=SN-001, got %+v", getOut1.Session)
	}

	// 6. DELETE /api/v1/datalogger/sessions/{id}
	reqDel := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/v1/datalogger/sessions/%d", s1.ID), nil)
	respDel, err := srv.App().Test(reqDel)
	if err != nil {
		t.Fatalf("DELETE session 1 failed: %v", err)
	}
	defer respDel.Body.Close()
	if respDel.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on delete, got %d", respDel.StatusCode)
	}

	reqGone := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/datalogger/sessions/%d", s1.ID), nil)
	respGone, err := srv.App().Test(reqGone)
	if err != nil {
		t.Fatalf("GET deleted session failed: %v", err)
	}
	defer respGone.Body.Close()
	if respGone.StatusCode != http.StatusNotFound {
		t.Errorf("expected 404 after delete, got %d", respGone.StatusCode)
	}
}

func TestDataloggerFilterAndPaginationEndpoints(t *testing.T) {
	srv, _, _ := setupTestServer(t)

	post := func(name, startISO, endISO string) {
		t.Helper()
		body := fmt.Sprintf(`{
			"name": %q,
			"device_model": "Elitech RC-51H",
			"records": [
				{"timestamp": %q, "temperature": 4.0, "humidity": 50.0, "flags": "—"},
				{"timestamp": %q, "temperature": 5.0, "humidity": 52.0, "flags": "—"}
			]
		}`, name, startISO, endISO)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/datalogger/sessions", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatalf("POST %s failed: %v", name, err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 creating %s, got %d", name, resp.StatusCode)
		}
	}

	post("Oct1-Nov12", "2026-10-01T00:00:00Z", "2026-11-12T23:00:00Z")
	post("Nov10-Dec1", "2026-11-10T06:00:00Z", "2026-12-01T12:00:00Z")
	post("Oct1-Nov9", "2026-10-01T00:00:00Z", "2026-11-09T20:00:00Z")
	post("Nov11-Dec1", "2026-11-11T00:00:00Z", "2026-12-01T12:00:00Z")

	// Inclusive filter on Nov 10 -> both Oct1-Nov12 and Nov10-Dec1 match
	req := httptest.NewRequest(http.MethodGet, "/api/v1/datalogger/sessions?from=2026-11-10&to=2026-11-10&limit=1&offset=0", nil)
	resp, err := srv.App().Test(req)
	if err != nil {
		t.Fatalf("GET filtered failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on filtered GET, got %d", resp.StatusCode)
	}
	var out struct {
		Sessions []model.DataloggerSession `json:"sessions"`
		Total    int                       `json:"total"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode filtered response: %v", err)
	}
	if out.Total != 2 || len(out.Sessions) != 1 {
		t.Fatalf("expected total=2 and page len=1, got total=%d len=%d", out.Total, len(out.Sessions))
	}

	// Invalid date range returns 400
	reqBad := httptest.NewRequest(http.MethodGet, "/api/v1/datalogger/sessions?from=2026-11-15&to=2026-11-10", nil)
	respBad, err := srv.App().Test(reqBad)
	if err != nil {
		t.Fatalf("GET bad range failed: %v", err)
	}
	defer respBad.Body.Close()
	if respBad.StatusCode != http.StatusBadRequest {
		t.Errorf("expected 400 for inverted date range, got %d", respBad.StatusCode)
	}
}

func TestDataloggerProfileEndpoints(t *testing.T) {
	// 1. Auth-disabled CRUD, complete-field round-trip, and validation
	srv, store, _ := setupTestServer(t)

	desc100 := strings.Repeat("X", 100)
	validManual := fmt.Sprintf(`{
		"name": "Cold Chain Standard",
		"config": {
			"interval_seconds": 60,
			"duration_seconds": null,
			"start_mode": "manual",
			"start_delay_seconds": 90,
			"scheduled_start_local": "2026-11-24T12:00:00",
			"trip_number": "TRIP-001",
			"trip_description": %q
		}
	}`, desc100)

	postProfile := func(server *api.Server, body string, cookie *http.Cookie) *http.Response {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/datalogger/profiles", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		resp, err := server.App().Test(req)
		if err != nil {
			t.Fatalf("POST profile request failed: %v", err)
		}
		return resp
	}

	respCreate := postProfile(srv, validManual, nil)
	if respCreate.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(respCreate.Body)
		respCreate.Body.Close()
		t.Fatalf("expected 200 creating profile, got %d: %s", respCreate.StatusCode, string(b))
	}
	var created1 struct {
		Status string `json:"status"`
		ID     int64  `json:"id"`
	}
	if err := json.NewDecoder(respCreate.Body).Decode(&created1); err != nil {
		respCreate.Body.Close()
		t.Fatalf("decode create profile response: %v", err)
	}
	respCreate.Body.Close()
	if created1.Status != "ok" || created1.ID <= 0 {
		t.Fatalf("unexpected create profile output: %+v", created1)
	}

	validTimer := `{
		"name": "Airport Timed Run",
		"config": {
			"interval_seconds": 120,
			"duration_seconds": 86400,
			"start_mode": "timer",
			"start_delay_seconds": 90,
			"scheduled_start_local": "2020-01-15T09:30:00",
			"trip_number": "TIMED-01",
			"trip_description": "Timed departure"
		}
	}`
	respCreate2 := postProfile(srv, validTimer, nil)
	if respCreate2.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(respCreate2.Body)
		respCreate2.Body.Close()
		t.Fatalf("expected 200 creating timer profile, got %d: %s", respCreate2.StatusCode, string(b))
	}
	var created2 struct {
		ID int64 `json:"id"`
	}
	_ = json.NewDecoder(respCreate2.Body).Decode(&created2)
	respCreate2.Body.Close()

	// List profiles and verify canonicalization + exact JSON object shape
	respList, err := srv.App().Test(httptest.NewRequest(http.MethodGet, "/api/v1/datalogger/profiles", nil))
	if err != nil || respList.StatusCode != http.StatusOK {
		t.Fatalf("GET profiles failed: resp=%v err=%v", respList, err)
	}
	var listOut struct {
		Profiles []model.DataloggerProfile `json:"profiles"`
	}
	if err := json.NewDecoder(respList.Body).Decode(&listOut); err != nil {
		respList.Body.Close()
		t.Fatalf("decode profiles list: %v", err)
	}
	respList.Body.Close()
	if len(listOut.Profiles) != 2 {
		t.Fatalf("expected 2 profiles, got %d", len(listOut.Profiles))
	}
	// Ordered by name: Airport Timed Run, then Cold Chain Standard
	if listOut.Profiles[0].Name != "Airport Timed Run" || listOut.Profiles[0].Config.StartDelaySeconds != 0 || listOut.Profiles[0].Config.DurationSeconds == nil || *listOut.Profiles[0].Config.DurationSeconds != 86400 || listOut.Profiles[0].Config.ScheduledStartLocal == nil || *listOut.Profiles[0].Config.ScheduledStartLocal != "2020-01-15T09:30:00" {
		t.Fatalf("unexpected timer profile round-trip: %+v", listOut.Profiles[0])
	}
	if listOut.Profiles[1].Name != "Cold Chain Standard" || listOut.Profiles[1].Config.StartDelaySeconds != 90 || listOut.Profiles[1].Config.DurationSeconds != nil || listOut.Profiles[1].Config.ScheduledStartLocal != nil || listOut.Profiles[1].Config.TripDescription != desc100 {
		t.Fatalf("unexpected manual profile round-trip: %+v", listOut.Profiles[1])
	}

	// Validation & duplicate rejections (HTTP 400)
	badPayloads := []struct {
		name string
		body string
	}{
		{
			name: "case-insensitive duplicate name",
			body: strings.Replace(validManual, `"Cold Chain Standard"`, `"cold chain standard"`, 1),
		},
		{
			name: "delay 91 rejected",
			body: `{
				"name": "Bad Delay 91",
				"config": {
					"interval_seconds": 60,
					"duration_seconds": null,
					"start_mode": "manual",
					"start_delay_seconds": 91,
					"scheduled_start_local": null,
					"trip_number": "T1",
					"trip_description": ""
				}
			}`,
		},
		{
			name: "delay 655360 rejected",
			body: `{
				"name": "Bad Delay Max",
				"config": {
					"interval_seconds": 60,
					"duration_seconds": null,
					"start_mode": "manual",
					"start_delay_seconds": 655360,
					"scheduled_start_local": null,
					"trip_number": "T1",
					"trip_description": ""
				}
			}`,
		},
		{
			name: "description 101 rejected",
			body: fmt.Sprintf(`{
				"name": "Long Desc",
				"config": {
					"interval_seconds": 60,
					"duration_seconds": null,
					"start_mode": "immediate",
					"start_delay_seconds": 0,
					"scheduled_start_local": null,
					"trip_number": "T1",
					"trip_description": %q
				}
			}`, desc100+"Y"),
		},
		{
			name: "invalid calendar 2026-02-30 rejected",
			body: `{
				"name": "Bad Calendar",
				"config": {
					"interval_seconds": 60,
					"duration_seconds": null,
					"start_mode": "timer",
					"start_delay_seconds": 0,
					"scheduled_start_local": "2026-02-30T10:00:00",
					"trip_number": "T1",
					"trip_description": ""
				}
			}`,
		},
		{
			name: "missing Timer schedule rejected",
			body: `{
				"name": "Missing Schedule",
				"config": {
					"interval_seconds": 60,
					"duration_seconds": null,
					"start_mode": "timer",
					"start_delay_seconds": 0,
					"scheduled_start_local": null,
					"trip_number": "T1",
					"trip_description": ""
				}
			}`,
		},
		{
			name: "partial config missing field rejected",
			body: `{
				"name": "Partial Config",
				"config": {
					"interval_seconds": 60,
					"start_mode": "immediate"
				}
			}`,
		},
		{
			name: "unsupported config field rejected",
			body: `{
				"name": "Unsupported LCD Field",
				"config": {
					"interval_seconds": 60,
					"duration_seconds": null,
					"start_mode": "immediate",
					"start_delay_seconds": 0,
					"scheduled_start_local": null,
					"trip_number": "T1",
					"trip_description": "",
					"lcd_timeout": 15
				}
			}`,
		},
	}
	for _, tc := range badPayloads {
		resp := postProfile(srv, tc.body, nil)
		if resp.StatusCode != http.StatusBadRequest {
			b, _ := io.ReadAll(resp.Body)
			t.Errorf("case %q: expected 400, got %d: %s", tc.name, resp.StatusCode, string(b))
		}
		resp.Body.Close()
	}

	// Update existing and missing
	updateBody := `{
		"name": "Cold Chain Standard Updated",
		"config": {
			"interval_seconds": 300,
			"duration_seconds": null,
			"start_mode": "immediate",
			"start_delay_seconds": 0,
			"scheduled_start_local": null,
			"trip_number": "TRIP-009",
			"trip_description": "Updated"
		}
	}`
	reqUpdate := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/v1/datalogger/profiles/%d", created1.ID), strings.NewReader(updateBody))
	reqUpdate.Header.Set("Content-Type", "application/json")
	respUpdate, err := srv.App().Test(reqUpdate)
	if err != nil || respUpdate.StatusCode != http.StatusOK {
		t.Fatalf("PUT profile failed: resp=%v err=%v", respUpdate, err)
	}
	respUpdate.Body.Close()

	reqUpdateMissing := httptest.NewRequest(http.MethodPut, "/api/v1/datalogger/profiles/99999", strings.NewReader(updateBody))
	reqUpdateMissing.Header.Set("Content-Type", "application/json")
	respUpdateMissing, _ := srv.App().Test(reqUpdateMissing)
	if respUpdateMissing.StatusCode != http.StatusNotFound {
		t.Errorf("expected 404 updating missing profile, got %d", respUpdateMissing.StatusCode)
	}
	respUpdateMissing.Body.Close()

	// Delete existing and missing
	reqDel := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/v1/datalogger/profiles/%d", created2.ID), nil)
	respDel, err := srv.App().Test(reqDel)
	if err != nil || respDel.StatusCode != http.StatusOK {
		t.Fatalf("DELETE profile failed: resp=%v err=%v", respDel, err)
	}
	respDel.Body.Close()

	reqDelMissing := httptest.NewRequest(http.MethodDelete, "/api/v1/datalogger/profiles/99999", nil)
	respDelMissing, _ := srv.App().Test(reqDelMissing)
	if respDelMissing.StatusCode != http.StatusNotFound {
		t.Errorf("expected 404 deleting missing profile, got %d", respDelMissing.StatusCode)
	}
	respDelMissing.Body.Close()

	// Survival across ClearData
	if err := store.ClearData(context.Background()); err != nil {
		t.Fatalf("ClearData failed: %v", err)
	}
	respAfterClear, _ := srv.App().Test(httptest.NewRequest(http.MethodGet, "/api/v1/datalogger/profiles", nil))
	var listAfterClear struct {
		Profiles []model.DataloggerProfile `json:"profiles"`
	}
	_ = json.NewDecoder(respAfterClear.Body).Decode(&listAfterClear)
	respAfterClear.Body.Close()
	if len(listAfterClear.Profiles) != 1 || listAfterClear.Profiles[0].Name != "Cold Chain Standard Updated" {
		t.Fatalf("expected profile to survive ClearData, got %+v", listAfterClear.Profiles)
	}

	// 2. RBAC checks: guest denied, user list allowed / mutation denied, admin mutation allowed
	jwtSecret := "test-jwt-secret-key-32-chars-long!"
	authCfg := &config.Config{
		GoogleClientID: "test-client-id.apps.googleusercontent.com",
		JWTSecret:      jwtSecret,
	}
	authSrv, authStore, _ := setupTestServer(t, authCfg)
	ctx := context.Background()
	grantDefaultUser(t, authStore, model.PermLoggerProfileRead)

	guestUser, _ := authStore.UpsertUser(ctx, "guest@example.com", "Guest", "")
	normalUser, _ := authStore.UpsertUser(ctx, "user@example.com", "User", "")
	_ = authStore.AssignUserRole(ctx, storage.AccessContext{AuthDisabled: true}, "user@example.com", 2)
	normalUser.Role = "user"
	adminUser, _ := authStore.UpsertUser(ctx, "admin@example.com", "Admin", "")
	_ = authStore.AssignUserRole(ctx, storage.AccessContext{AuthDisabled: true}, "admin@example.com", 3)
	adminUser.Role = "admin"

	guestToken, _ := auth.GenerateToken(jwtSecret, guestUser, nil)
	userToken, _ := auth.GenerateToken(jwtSecret, normalUser, nil)
	adminToken, _ := auth.GenerateToken(jwtSecret, adminUser, nil)

	guestCookie := &http.Cookie{Name: "warehouse_session", Value: guestToken}
	userCookie := &http.Cookie{Name: "warehouse_session", Value: userToken}
	adminCookie := &http.Cookie{Name: "warehouse_session", Value: adminToken}

	// Guest denied on GET and POST
	reqGuestGet := httptest.NewRequest(http.MethodGet, "/api/v1/datalogger/profiles", nil)
	reqGuestGet.AddCookie(guestCookie)
	respGuestGet, _ := authSrv.App().Test(reqGuestGet)
	if respGuestGet.StatusCode != http.StatusForbidden {
		t.Errorf("expected 403 for guest GET profiles, got %d", respGuestGet.StatusCode)
	}
	respGuestGet.Body.Close()

	respGuestPost := postProfile(authSrv, validManual, guestCookie)
	if respGuestPost.StatusCode != http.StatusForbidden {
		t.Errorf("expected 403 for guest POST profiles, got %d", respGuestPost.StatusCode)
	}
	respGuestPost.Body.Close()

	// User allowed on GET, denied on POST/PUT/DELETE
	reqUserGet := httptest.NewRequest(http.MethodGet, "/api/v1/datalogger/profiles", nil)
	reqUserGet.AddCookie(userCookie)
	respUserGet, _ := authSrv.App().Test(reqUserGet)
	if respUserGet.StatusCode != http.StatusOK {
		t.Errorf("expected 200 for user GET profiles, got %d", respUserGet.StatusCode)
	}
	respUserGet.Body.Close()

	respUserPost := postProfile(authSrv, validManual, userCookie)
	if respUserPost.StatusCode != http.StatusForbidden {
		t.Errorf("expected 403 for user POST profiles, got %d", respUserPost.StatusCode)
	}
	respUserPost.Body.Close()

	// Admin allowed on POST/PUT/DELETE
	respAdminPost := postProfile(authSrv, validManual, adminCookie)
	if respAdminPost.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(respAdminPost.Body)
		respAdminPost.Body.Close()
		t.Fatalf("expected 200 for admin POST profiles, got %d: %s", respAdminPost.StatusCode, string(b))
	}
	var adminCreated struct {
		ID int64 `json:"id"`
	}
	_ = json.NewDecoder(respAdminPost.Body).Decode(&adminCreated)
	respAdminPost.Body.Close()

	reqUserPut := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/v1/datalogger/profiles/%d", adminCreated.ID), strings.NewReader(updateBody))
	reqUserPut.Header.Set("Content-Type", "application/json")
	reqUserPut.AddCookie(userCookie)
	respUserPut, _ := authSrv.App().Test(reqUserPut)
	if respUserPut.StatusCode != http.StatusForbidden {
		t.Errorf("expected 403 for user PUT profile, got %d", respUserPut.StatusCode)
	}
	respUserPut.Body.Close()

	reqAdminPut := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/v1/datalogger/profiles/%d", adminCreated.ID), strings.NewReader(updateBody))
	reqAdminPut.Header.Set("Content-Type", "application/json")
	reqAdminPut.AddCookie(adminCookie)
	respAdminPut, _ := authSrv.App().Test(reqAdminPut)
	if respAdminPut.StatusCode != http.StatusOK {
		t.Errorf("expected 200 for admin PUT profile, got %d", respAdminPut.StatusCode)
	}
	respAdminPut.Body.Close()

	reqUserDel := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/v1/datalogger/profiles/%d", adminCreated.ID), nil)
	reqUserDel.AddCookie(userCookie)
	respUserDel, _ := authSrv.App().Test(reqUserDel)
	if respUserDel.StatusCode != http.StatusForbidden {
		t.Errorf("expected 403 for user DELETE profile, got %d", respUserDel.StatusCode)
	}
	respUserDel.Body.Close()

	reqAdminDel := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/v1/datalogger/profiles/%d", adminCreated.ID), nil)
	reqAdminDel.AddCookie(adminCookie)
	respAdminDel, _ := authSrv.App().Test(reqAdminDel)
	if respAdminDel.StatusCode != http.StatusOK {
		t.Errorf("expected 200 for admin DELETE profile, got %d", respAdminDel.StatusCode)
	}
	respAdminDel.Body.Close()
}
