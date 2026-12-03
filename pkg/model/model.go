// Package model defines the core data structures for warehouse order tracking data.
package model

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// RawOrderRow represents a single unparsed row directly mapped from the Google Sheet or CSV.
// All fields are strings to prevent conversion errors from irregular human input in spreadsheet cells.
type RawOrderRow struct {
	RowIndex           int    `json:"row_index,omitempty" gsheets:"-"`
	Tanggal            string `json:"tanggal" gsheets:"Tanggal"`
	Customer           string `json:"customer" gsheets:"Customer"`
	Area               string `json:"area" gsheets:"Area"`
	NamaBarang         string `json:"nama_barang" gsheets:"Nama Barang"`
	Jumlah             string `json:"jumlah" gsheets:"Jumlah"`
	Satuan             string `json:"satuan" gsheets:"Satuan"`
	TanggalPengiriman  string `json:"tanggal_pengiriman" gsheets:"Tanggal Pengiriman"`
	LeadTimePengiriman string `json:"lead_time_pengiriman" gsheets:"Lead Time Pengiriman"`
	JumlahTerkirim     string `json:"jumlah_terkirim" gsheets:"Jumlah Terkirim"`
	BelumTerkirim      string `json:"belum_terkirim" gsheets:"Belum Terkirim"`
	StatusOrder        string `json:"status_order" gsheets:"Status Order"`
	StatusBarang       string `json:"status_barang" gsheets:"Status Barang"`
	Keterangan         string `json:"keterangan" gsheets:"Keterangan"`
	Catatan            string `json:"catatan" gsheets:"Catatan"`
}

// NormalizedItem represents a flat, normalized order item with forward-filled Tanggal,
// Customer, and Area, along with the 1-based sheet row number.
type NormalizedItem struct {
	RowIndex           int       `json:"row_index"`
	OrderID            string    `json:"order_id,omitempty"`
	OrderNumber        string    `json:"order_number,omitempty"`
	EcatalogNumber     string    `json:"ecatalog_number,omitempty"`
	Tanggal            time.Time `json:"tanggal" format:"date"`
	Customer           string    `json:"customer"`
	Area               string    `json:"area"`
	NamaBarang         string    `json:"nama_barang"`
	Jumlah             string    `json:"jumlah"`
	Satuan             string    `json:"satuan"`
	TanggalPengiriman  string    `json:"tanggal_pengiriman"`
	LeadTimePengiriman string    `json:"lead_time_pengiriman"`
	JumlahTerkirim     string    `json:"jumlah_terkirim"`
	BelumTerkirim      string    `json:"belum_terkirim"`
	StatusOrder        string    `json:"status_order"`
	StatusBarang       string    `json:"status_barang"`
	Keterangan         string    `json:"keterangan"`
	Catatan            string    `json:"catatan"`
	StartsNewOrder     bool      `json:"-"`
}

// Order represents a grouped order belonging to a specific customer on a specific date,
// containing one or more ordered line items.
type Order struct {
	ID             string      `json:"id"`
	OrderNumber    string      `json:"order_number,omitempty"`
	EcatalogNumber string      `json:"ecatalog_number,omitempty"`
	Tanggal        time.Time   `json:"tanggal" format:"date"`
	Customer       string      `json:"customer"`
	Area           string      `json:"area"`
	Items          []OrderItem `json:"items"`
}

// OrderItem represents a line item within a grouped Order.
type OrderItem struct {
	RowIndex           int    `json:"row_index"`
	OrderNumber        string `json:"order_number,omitempty"`
	EcatalogNumber     string `json:"ecatalog_number,omitempty"`
	Area               string `json:"area,omitempty"`
	NamaBarang         string `json:"nama_barang"`
	Jumlah             string `json:"jumlah"`
	Satuan             string `json:"satuan"`
	TanggalPengiriman  string `json:"tanggal_pengiriman"`
	LeadTimePengiriman string `json:"lead_time_pengiriman"`
	JumlahTerkirim     string `json:"jumlah_terkirim"`
	BelumTerkirim      string `json:"belum_terkirim"`
	StatusOrder        string `json:"status_order"`
	StatusBarang       string `json:"status_barang"`
	Keterangan         string `json:"keterangan"`
	Catatan            string `json:"catatan"`
}

// CustomerAlias defines a customer variant spelling alias mapped to a canonical customer name and optional linked area.
type CustomerAlias struct {
	Alias     string `json:"alias,omitempty"`
	Canonical string `json:"canonical"`
	Area      string `json:"area,omitempty"`
}

// ParseDate parses supported date strings (ISO YYYY-MM-DD or DD/MM/YYYY) as a UTC midnight calendar date.
// Blank or unparseable input returns zero time.Time without any timezone conversion.
func ParseDate(raw string) time.Time {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}
	}
	// Try ISO YYYY-MM-DD (including with ISO time like 2026-01-02T00:00:00Z)
	if len(trimmed) >= 10 && trimmed[4] == '-' && trimmed[7] == '-' {
		if t, err := time.Parse("2006-01-02", trimmed[:10]); err == nil {
			return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
		}
	}
	// Try DD/MM/YYYY
	if t, err := time.ParseInLocation("02/01/2006", trimmed, time.UTC); err == nil {
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	}
	// Try single digit day/month DD/MM/YYYY
	parts := strings.Split(trimmed, "/")
	if len(parts) == 3 {
		d, err1 := strconv.Atoi(parts[0])
		m, err2 := strconv.Atoi(parts[1])
		y, err3 := strconv.Atoi(parts[2])
		if err1 == nil && err2 == nil && err3 == nil && y >= 1000 && m >= 1 && m <= 12 && d >= 1 && d <= 31 {
			t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
			if t.Year() == y && int(t.Month()) == m && t.Day() == d {
				return t
			}
		}
	}
	return time.Time{}
}

// MarshalJSON formats Tanggal as an ISO date string (YYYY-MM-DD) or empty string when zero,
// avoiding any timestamp or local-time timezone shift.
func (n NormalizedItem) MarshalJSON() ([]byte, error) {
	type Alias NormalizedItem
	var tanggalStr string
	if !n.Tanggal.IsZero() {
		tanggalStr = n.Tanggal.UTC().Format("2006-01-02")
	}
	return json.Marshal(&struct {
		Alias
		Tanggal string `json:"tanggal"`
	}{
		Alias:   Alias(n),
		Tanggal: tanggalStr,
	})
}

// UnmarshalJSON unmarshals NormalizedItem from JSON, parsing Tanggal as a UTC midnight date.
func (n *NormalizedItem) UnmarshalJSON(data []byte) error {
	type Alias NormalizedItem
	aux := struct {
		*Alias
		Tanggal string `json:"tanggal"`
	}{
		Alias: (*Alias)(n),
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	n.Tanggal = ParseDate(aux.Tanggal)
	return nil
}

// MarshalJSON formats Tanggal as an ISO date string (YYYY-MM-DD) or empty string when zero,
// avoiding any timestamp or local-time timezone shift.
func (o Order) MarshalJSON() ([]byte, error) {
	type Alias Order
	var tanggalStr string
	if !o.Tanggal.IsZero() {
		tanggalStr = o.Tanggal.UTC().Format("2006-01-02")
	}
	return json.Marshal(&struct {
		Alias
		Tanggal string `json:"tanggal"`
	}{
		Alias:   Alias(o),
		Tanggal: tanggalStr,
	})
}

// UnmarshalJSON unmarshals Order from JSON, parsing Tanggal as a UTC midnight date.
func (o *Order) UnmarshalJSON(data []byte) error {
	type Alias Order
	aux := struct {
		*Alias
		Tanggal string `json:"tanggal"`
	}{
		Alias: (*Alias)(o),
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	o.Tanggal = ParseDate(aux.Tanggal)
	return nil
}

// User represents an authenticated system user.
type User struct {
	ID          int64     `json:"id"`
	Email       string    `json:"email"`
	Name        string    `json:"name"`
	Picture     string    `json:"picture"`
	Role        string    `json:"role"`
	Locale      string    `json:"locale"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	Permissions []string  `json:"permissions,omitempty"`
}

// WorkdayPolicy defines an active workday schedule effective from a specific calendar date (YYYY-MM-DD).
type WorkdayPolicy struct {
	EffectiveFrom string   `json:"effective_from"`
	WorkDays      []string `json:"work_days"`
}

// LabelLayoutPreset stores a reusable label-element arrangement independently of paper dimensions.
type LabelLayoutPreset struct {
	ID          int64  `json:"id,omitempty"`
	Name        string `json:"name"`
	LabelLayout string `json:"label_layout"`
	CreatedAt   string `json:"created_at,omitempty"`
	UpdatedAt   string `json:"updated_at,omitempty"`
}

type BarcodePresetSettings struct {
	Symbology        string   `json:"symbology"`
	BarcodeHeight    string   `json:"barcode_height"`
	FontSize         string   `json:"font_size"`
	QtyMode          string   `json:"qty_mode"`
	SkipCount        *int     `json:"skip_count,omitempty"`
	ShowScreenBorder *bool    `json:"show_screen_border,omitempty"`
	Zoom             *float64 `json:"zoom,omitempty"`
}

func DefaultBarcodePresetSettings() BarcodePresetSettings {
	skipCount := 0
	showScreenBorder := true
	zoom := 1.0
	return BarcodePresetSettings{
		Symbology: string(BarcodeCode128), BarcodeHeight: string(BarcodeHeightMedium), FontSize: string(BarcodeFontMedium), QtyMode: string(BarcodeQuantityMultiply),
		SkipCount: &skipCount, ShowScreenBorder: &showScreenBorder, Zoom: &zoom,
	}
}

// PageDesign represents a customizable barcode printing layout.
type PageDesign struct {
	ID            int64                  `json:"id,omitempty"`
	Name          string                 `json:"name"`
	Paper         string                 `json:"paper,omitempty"`
	PaperWidthMM  float64                `json:"paper_width_mm,omitempty"`
	PaperHeightMM float64                `json:"paper_height_mm,omitempty"`
	LabelWidthMM  float64                `json:"label_width_mm"`
	LabelHeightMM float64                `json:"label_height_mm"`
	Cols          int                    `json:"cols"`
	Rows          int                    `json:"rows"`
	GapXMM        float64                `json:"gap_x_mm,omitempty"`
	GapYMM        float64                `json:"gap_y_mm,omitempty"`
	MarginTopMM   float64                `json:"margin_top_mm,omitempty"`
	MarginLeftMM  float64                `json:"margin_left_mm,omitempty"`
	IsAuditSheet  bool                   `json:"is_audit_sheet,omitempty"`
	LabelLayout   *string                `json:"label_layout,omitempty"`
	Settings      *BarcodePresetSettings `json:"settings,omitempty"`
	CreatedAt     string                 `json:"created_at,omitempty"`
	UpdatedAt     string                 `json:"updated_at,omitempty"`
}

// DeliveryDriver represents a delivery person who can be assigned to delivery runs.
type DeliveryDriver struct {
	ID        int64  `json:"id,omitempty"`
	Name      string `json:"name"`
	Phone     string `json:"phone,omitempty"`
	Vehicle   string `json:"vehicle,omitempty"`
	Active    bool   `json:"active,omitempty"`
	CreatedAt string `json:"created_at,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

// DeliveryRun represents a planned or active warehouse delivery dispatch run assigned to a driver.
type DeliveryRun struct {
	ID           int64             `json:"id,omitempty"`
	Title        string            `json:"title,omitempty"`
	DriverID     int64             `json:"driver_id,omitempty"`
	DriverName   string            `json:"driver_name"`
	Areas        []string          `json:"areas,omitempty"`
	DeliveryDate string            `json:"delivery_date"`
	Status       string            `json:"status,omitempty"`
	Notes        string            `json:"notes,omitempty"`
	TotalItems   int               `json:"total_items,omitempty"`
	PickedItems  int               `json:"picked_items,omitempty"`
	Items        []DeliveryRunItem `json:"items"`
	CreatedAt    string            `json:"created_at,omitempty"`
	UpdatedAt    string            `json:"updated_at,omitempty"`
}

// DeliveryRunItem represents a selected order line item and planned delivery quantity in a DeliveryRun.
type DeliveryRunItem struct {
	ID             int64  `json:"id,omitempty"`
	RunID          int64  `json:"run_id,omitempty"`
	SourceKey      string `json:"source_key,omitempty"`
	RowIndex       int    `json:"row_index,omitempty"`
	OrderID        string `json:"order_id,omitempty"`
	OrderNumber    string `json:"order_number,omitempty"`
	EcatalogNumber string `json:"ecatalog_number,omitempty"`
	Tanggal        string `json:"tanggal,omitempty"`
	Customer       string `json:"customer,omitempty"`
	Area           string `json:"area,omitempty"`
	NamaBarang     string `json:"nama_barang"`
	Satuan         string `json:"satuan,omitempty"`
	Jumlah         string `json:"jumlah,omitempty"`
	BelumTerkirim  string `json:"belum_terkirim,omitempty"`
	PlannedQty     string `json:"planned_qty"`
	StatusOrder    string `json:"status_order,omitempty"`
	StatusBarang   string `json:"status_barang,omitempty"`
	Keterangan     string `json:"keterangan,omitempty"`
	Catatan        string `json:"catatan,omitempty"`
	Note           string `json:"note,omitempty"`
	Picked         bool   `json:"picked,omitempty"`
	PickedAt       string `json:"picked_at,omitempty"`
}

// BuildDeliveryItemSourceKey constructs a stable, source-agnostic identity key for a line item
// that works across both Spreadsheet rows and future Accurate Online synced items.
func BuildDeliveryItemSourceKey(orderNumber, orderID, customer, namaBarang string, rowIndex int) string {
	docKey := strings.TrimSpace(orderNumber)
	if docKey == "" {
		docKey = strings.TrimSpace(orderID)
	}
	cleanCust := strings.ToLower(strings.TrimSpace(customer))
	cleanItem := strings.ToLower(strings.TrimSpace(namaBarang))
	if rowIndex > 0 {
		return fmt.Sprintf("%s:%d:%s:%s", docKey, rowIndex, cleanCust, cleanItem)
	}
	return fmt.Sprintf("%s:%s:%s", docKey, cleanCust, cleanItem)
}

// DataloggerSession represents a stored Elitech data logger recording session.
type DataloggerSession struct {
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	DeviceModel  string  `json:"device_model"`
	SerialNumber string  `json:"serial_number"`
	RecordCount  int     `json:"record_count"`
	StartTime    string  `json:"start_time"`
	EndTime      string  `json:"end_time"`
	TempMin      float64 `json:"temp_min"`
	TempMax      float64 `json:"temp_max"`
	HasHumidity  bool    `json:"has_humidity"`
	CreatedAt    string  `json:"created_at"`
}

// DataloggerRecord represents a single timestamped temperature/humidity reading.
type DataloggerRecord struct {
	ID          int64    `json:"id,omitempty"`
	SessionID   int64    `json:"session_id,omitempty"`
	Timestamp   string   `json:"timestamp"`
	Temperature float64  `json:"temperature"`
	Humidity    *float64 `json:"humidity"`
	Flags       string   `json:"flags"`
}

// DataloggerImportPayload is the request payload for saving a new datalogger session.
type DataloggerImportPayload struct {
	Name         string             `json:"name"`
	DeviceModel  string             `json:"device_model,omitempty"`
	SerialNumber string             `json:"serial_number,omitempty"`
	Records      []DataloggerRecord `json:"records"`
}

// DataloggerConfiguration represents the device configuration parameters for an Elitech data logger.
type DataloggerConfiguration struct {
	IntervalSeconds     int     `json:"interval_seconds"`
	DurationSeconds     *int64  `json:"duration_seconds"`
	StartMode           string  `json:"start_mode"`
	StartDelaySeconds   int     `json:"start_delay_seconds"`
	ScheduledStartLocal *string `json:"scheduled_start_local"`
	TripNumber          string  `json:"trip_number"`
	TripDescription     string  `json:"trip_description"`
}

// DataloggerProfile represents a saved, reusable data logger configuration profile.
type DataloggerProfile struct {
	ID        int64                   `json:"id"`
	Name      string                  `json:"name"`
	Config    DataloggerConfiguration `json:"config"`
	CreatedAt string                  `json:"created_at"`
	UpdatedAt string                  `json:"updated_at"`
}
