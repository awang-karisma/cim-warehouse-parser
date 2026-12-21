# Warehouse Parser

Automated order ingestion, normalization, and visualization system.

`warehouse-parser` ingests semi-structured, human-maintained order tracking spreadsheets (from Google Sheets API v4 or fallback CSV files) where operators omit repeated cells, group multi-part shipments into freeform text strings, and use regional abbreviations. It normalizes records, extracts e-catalog identifiers, resolves customer spelling aliases, maintains an atomic SQLite or PostgreSQL mirror, and serves data through a type-safe REST API with Server-Sent Events (SSE) and an interactive SolidJS dashboard.

---

## Features

- **Automated Spreadsheet Normalization**:
  - Forward-fills omitted dates, customer names, and NTB regional areas across sequential rows.
  - Two-pass customer area inheritance across orders.
  - Regex extraction of e-catalog identifiers (`EP-[A-Z0-9]+`).
  - Tokenizes delivery strings (e.g. `DD/MM/YYYY (qty)`) into distinct shipment schedules.
  - Sequential order grouping (`ORD-0001`, `ORD-0002`).

- **Customer Alias Engine**:
  - Resolves variant customer names to canonical targets (e.g., `RSUD Narmada` $\rightarrow$ `RS Narmada`).
  - Dedicated Customer Aliases view (`/customer-aliases`) with live search, canonical grouping, and in-place editing for canonical names and linked areas.
  - Contextual inline alias assignment retained in Customer View (`/customers`).
  - Versioned JSON document export and atomic parse-verified JSON import (`mode=merge` or `mode=replace`).
  - Standard JSON schema: `{"version": 1, "aliases": [{"alias": "Alias", "canonical": "Canonical", "area": "Area"}]}` (`area` is optional and defaults to `""`).
- **SQLite / PostgreSQL Mirror**:
  - SQLite is the default using pure Go `modernc.org/sqlite` with WAL; PostgreSQL is opt-in using `pgx`. Both use the same storage layer and business queries.
  - Schema versions are tracked with Goose. A fresh or unversioned SQLite database is adopted on first server startup; later upgrades require the server stopped and `warehouse-server db up`. Inspect without changing the database using `warehouse-server db status`; `warehouse-server db down <target-version>` refuses targets below baseline 1. Back up the stopped database together with its WAL before migration; the baseline cannot reconstruct pre-versioned data.
  - Schema version 2 adds a derived delivery date sort key; downgrading to version 1 removes only that key and its auxiliary indexes, preserving shipment dates and quantities. Upgrade again to reconstruct it.
  - Atomic transactions via `SyncMirror()` (cleans and recreates order state without data tearing).

- **Background Synchronization Worker**:
  - Periodic polling with configurable sync interval (e.g. `15m`, `1h`).
  - Active working hours window evaluation (`08:00–17:00`, Monday–Saturday in `Asia/Makassar` / UTC+8).
  - Real-time event broadcasting over Server-Sent Events (`/api/v1/sync/events`).

- **Operational Dashboard & Date-Ranged History**:
  - Opens on the current WITA calendar day. The date toolbar supports manual From/To dates plus Today, 7-day, 30-day, 3-month, 6-month, and 1-year presets; invalid ranges suspend historical requests.
  - `GET /api/v1/dashboard/operations` supplies three all-date operational counts: orders with a `BELUM SELESAI` item, shelf-ready unfinished line items with positive remaining quantity **excluding customer-held `PENDING` items**, and delivery runs in `PLANNED`, `PICKING`, `READY`, or `DISPATCHED`. These are independent of the historical date picker; the backlog and shelf-ready links preserve their matching filters (`/orders?status=...`, `/items?ready_to_dispatch=true`), while active runs open Delivery Flow. Items CSV export supports `ready_to_dispatch=true` as well.
  - With `sync:read`, the dashboard polls `/api/v1/status` every 30 seconds and subscribes to sync events. It shows a WITA timestamp only when the latest attempt succeeded, warns when the mirror fails or becomes stale during work hours, and offers manual sync with `sync:trigger`. Dashboard data is still visible without sync telemetry; recent orders and drilldowns require their destination grant.
  - `GET /api/v1/dashboard/summary?from&to` returns order/item/customer/area totals, line-item status counts, and daily order volume over inclusive WITA order-placement dates. The Orders KPI links to `/orders?from&to` with those bounds; other KPI cards link to full lists (all dates), with that scope stated on the dashboard. Recent orders share the selected range.
  - `GET /api/v1/dashboard/pressure?from&to` ranks destinations and the top five customers by `BELUM SELESAI` + `PROSES` **line items** for orders placed in the selected inclusive date range. `PENDING` is shown separately as a customer hold, not counted as actionable unfinished work; cancellations are excluded. Area/customer links retain the date range in Orders. The section displays the average stored, policy-calculated lead time once per eligible completed item (not once per shipment row), with a completed-item count and an empty state when none qualify. An empty workload offers a 30-day range shortcut.
  - `GET /api/v1/dashboard/status-trend?from&to` selects the latest successful aggregate mirror snapshot per observed WITA date; empty successful mirrors are observations, unsynced days are gaps, and the status-population graph remains unchanged. `/api/v1/stats` remains global.
  - `GET /api/v1/dashboard/status-changes?from&to` counts each order once in the final status it newly reaches per successful WITA day. First appearances count; same-day intermediate states and reversals to the day's baseline do not. Disappearances do not count; reappearances keep their baseline. Empty successful days return `{}`, while unsynced and pre-tracking days have no point. Today's count is provisional until the day's last successful sync. Historical aggregate snapshots are not backfilled into per-order change history.
  - Dashboard time-series charts use Chart.js through `solid-chartjs` with independent, keyboard-accessible chart-type switches: order volume shows Bars or Line (weekly buckets beyond 14 days), status totals show Line or Stacked Bars, and per-order daily status changes show nonnegative Stacked Bars or an unsmoothed Line. Each chart has independent loading, error/retry, and no-history states; status changes share status normalization, gaps, selected dates, tooltips, and screen-reader summaries.
- **Google OAuth and Role-Based Access Control (RBAC)**:
  - Google login still establishes an HttpOnly `warehouse_session` cookie. The server re-reads the user, role, and grants on every protected request; existing sessions immediately reflect changes.
  - `guest` waits for approval with no grants. Approved `user` starts with no grants; its shared grants are editable. Custom roles carry explicit `resource:action` grants. Each user has one assignment.
  - `admin` and configured `superadmin` have every registered permission, including future permissions, without grant rows. Admins can appoint other admins but cannot change or delete themselves or configured superadmins. Delegates cannot manage stronger roles or accounts, assign admin, or edit their own role.
  - `/admin/roles` shows the capability catalog and role editor; `/admin/users` displays assignments and only the actions and role choices the server allows for each target.
  - Navigation, direct routes, secondary requests, and actions use the same capability contract. Approved users without workspace access can still refresh access, open preferences, or sign out. `/privacy` and `/terms` remain public.
  - Intentionally leaving `GOOGLE_CLIENT_ID` empty enables full local development access, including user and role administration. An auth error never enables that mode.
  - Technical reference (architecture, SQLite schema, delegation rules, file map, and implementation guide for adding permissions, pages, and subpages): [`docs/rbac.md`](docs/rbac.md).

- **Accurate Online Integration & Barcode Printing (`/barcode`)**:
  - Reusable Accurate API layer supporting both official Bearer-token API (with request signing and host redirect handling) and web automation login (with MFA/TOTP challenge support). The web login flow follows redirects only on the configured IdP host and scheme; redirects to other hosts or schemes are rejected to avoid forwarding authentication data.
  - Persistent SQLite session management (`accurate_session`) preserved across spreadsheet sync and database reset; Accurate logout clears persisted session data and replaces the active web-provider client and cookie jar.
  - Six transaction source adapters: Receive Item (`receive-item`), Purchase Order (`purchase-order`), Sales Order (`sales-order`), Delivery Order (`delivery-order`), Stock Opname Order (`stock-opname-order`), and Stock Opname Result (`stock-opname-result`).
  - Interactive barcode printing workspace with live vector barcode rendering (`CODE128`, `CODE39`, `EAN13`, `QRCODE`, `DATAMATRIX`) via `jsbarcode`, `qrcode-generator`, and `datamatrix-svg-ts`.
  - Preset templates & reusable custom designs: Tom & Jerry No. 108 (5×14) & No. 121 (2×5), Continuous Thermal Rolls (50×30mm, 40×20mm), A4 Stock Opname Audit Sheet, and reusable page designs in SQLite (`page_designs`) with full CRUD API. Designs persist geometry, optional element-coordinate `label_layout`, and all selected barcode/print/preview settings in `settings_json`; legacy rows/requests receive explicit defaults. Settings include symbology, barcode height, font size, quantity mode, leading skip count, preview guides, and preview zoom. Layout-only arrangements remain independent in `label_layout_presets`; product queue contents remain transient.
  - Independent label layout presets are persisted in `label_layout_presets`, separate from paper/page designs. Selecting or managing saved layouts requires the corresponding `preset` grants. Local design and printing with `barcode:print` do not require saved presets, saved designs, or Accurate Online access.
  - Single and Multiply quantity printing modes, instant barcode scanner input with Accurate Online live item autocomplete lookup, and transaction document importer (PO, SO, DO, Receive Item, Opname).
  - Print-isolated CSS: exact configured paper sizing, zero margins, application chrome completely hidden during printing.


- **Shipping Labels & Customer Delivery Profiles (`/shipping-labels`, `/customers/:name`)**:
  - Customer View (`/customers`) includes an area filter, persisted Card/List (`DataTable`) view toggle, bulk checkbox selection for printing, and detail links to `/customers/:name` (address, recipient name/phone, map coordinates, alias group, and order history).
  - Dedicated `/shipping-labels` workspace (`shipping:print`) builds a print queue from customer search, `/customers`, `/customers/:name`, or saved runs in `/delivery-flow`, supports per-customer sticker quantities with `1/N` package numbering when quantity > 1, configurable millimeter sticker dimensions, and zero-margin `@media print` output in fixed `PENGIRIM` / `PENERIMA` format.
  - Global company sender identity (`PENGIRIM`) is persisted in SQLite (`app_settings`) and configured in `/settings` (`system:read`).

- **Delivery Flow Workspace & Warehouse Picking (`/delivery-flow`)**:
  - **Two-Stage Dispatch Planning & Warehouse Picking Workflow**:
    1. *Stage 1 — Stock Readiness & Zero-Layout-Shift Item Selection (`?tab=plan`)*: Filters unfinished candidates and items by stock readiness. Both Stock Readiness and Show Client Holds start unchecked; blank/`-` stock statuses with positive remaining quantity remain visible and manually selectable until warehouse-only filtering is enabled. `+ Select Ready` still selects only `STOK GUDANG`. A fixed 5-column table (`Pick`, `Item Name`, `Stock Status`, `Order Status`, `Remote Rem.`) avoids layout shifts.
    2. *Stage 2 — Quantities, Picking Notes & Driver Workload (`?tab=configure`)*: Dedicated view renders only selected orders/items with always-mounted `Qty to Deliver` and `Picking Note` inputs. The configure text filter updates immediately and applies after 300ms idle. Stock toggles preserve their values across Plan/Configure switches and reset only after a successful save.
    3. *Stage 3 — Warehouse Preparation & Printable Manifest (`?tab=runs`)*: Mobile-ready warehouse picking checklist supporting two grouping modes: `By Destination Order` (delivery staging per customer stop) and `Consolidated Warehouse Pick List` (shelf pulling aggregated by product and unit with single-click bulk picking). Includes a printable A4 manifest (`.delivery-print-sheet`) with run metadata, structured table, and driver/supervisor/receiver signature blocks.
    4. *Sudden Driver Reassignment*: In `Warehouse Picking & Runs`, supervisor can instantly reassign or change the assigned driver directly on any active run in 1 click (`PATCH /api/v1/delivery-runs/:id/driver`) without re-entering the planner.
  - **Independent SQLite Persistence & Source-Agnostic Keys**:
    - Persists dispatch runs and items (`delivery_drivers`, `delivery_runs`, `delivery_run_items`) with stable source-agnostic identity keys (`source_key` via `BuildDeliveryItemSourceKey`), completely decoupled from remote sync tables and surviving `SyncMirror` and database clear operations.
  - **Automated Status Transitions**:
    - Toggling item picked status automatically advances run status: `PLANNED` $\rightarrow$ `PICKING` $\rightarrow$ `READY` (all items picked), with manual controls for `DISPATCHED` and `COMPLETED`.

  - **Mobile-Responsive Drawers & Design Tokens**:
    - Modernized with Kobalte `Tabs` primitives (`?tab=plan|configure|runs`) and semantic design tokens (`primary`, `destructive`, `status-selesai`, `status-pending`).
    - Responsive right `Sheet` drawers for Stage 1 (filters & area selection) and Stage 2 (driver workload & dispatch), and a left `Sheet` drawer for Stage 3 (run switching) via floating action buttons on mobile screens.
  - **Mobile Layout & Persistent Floating Pill Dock**:
    - **Persistent Floating Pill Dock**: Floating rounded bottom dock (`fixed bottom-2 left-2 right-2 rounded-2xl border bg-card/98 backdrop-blur-md shadow-2xl p-3.5 sm:p-4`) with comfortable `h-10` touch targets. Features real-time selection metrics, an outline Clear Selection button with trash icon, and an integrated filter drawer (hidden by default). The filter toggle displays the total count of enabled filters (omitting cluttering area text) and the Next button uses concise action copy (`Lanjut →` / `Next →`) to eliminate mobile text overflow. Stays anchored to the viewport across both Stage 1 (`?tab=plan`) and Stage 2 (`?tab=configure`). In Stage 2, the toolbar button is replaced by a clean navigation link (`← Kembali ke Pilih Barang`), mirrored directly within the dock header.
    - **Integrated Filter Drawer & Sidebar**: Text search filtering (`searchTerm`) is housed inside the floating dock's integrated drawer on mobile and the filter sidebar (`PlanSelectSidebarContent`) on desktop, removing redundant search inputs from the top toolbar. Filter count badge dynamically reflects active search queries, readiness toggles, and area filters.
    - **Design-System Micro-Pills & Product Units**: Separate, compact micro-pills for `status_barang` (e.g. `STOK GUDANG`) and `status_order` (e.g. `BELUM SELESAI`, `PENDING`) using uniform design system tokens and colors (`Badge.tsx`). The remaining quantity column consistently renders with product unit (`{remaining} / {total} {satuan}`), preventing text wrapping and preserving layout stability.
    - **Desktop Invariant**: Desktop rendering (`!isMobile()`) preserves the full 8-column main content table and 4-column right sidebar across all routes without layout shifts.
- **Elitech Data Logger Workspace (`/datalogger`, `/datalogger-records/:id`)**:
  - Accessible directly from the main sidebar under Tools (`navGroups.tools.datalogger` with thermometer icon).
  - Ingests Elitech USB temperature/humidity data loggers directly in Chromium browsers via WebHID or from Elitech / custom-mapped CSV exports, sharing a single live USB session across Import and Configuration tabs, binding pulled datasets into immutable device-serial snapshots, and utilizing a reusable `DeviceConnectSection` component.
  - Persists named recording sessions, readings, and reusable configuration profiles in SQLite (`datalogger_sessions`, `datalogger_records`, `datalogger_profiles`) independently of spreadsheet resyncs, exposed via `/api/v1/datalogger/*` (with inclusive date overlap filtering, text search, customizable pagination, and role-gated profile CRUD).
  - Fully localized across English and Indonesian (`web/src/i18n/`) with unified translations for tabs, KPI cards, sessions directory, responsive mobile cards, graph view, import forms, date filter, and pagination.
  - Dedicated Configuration tab (`?tab=config`) supporting RC-5+ logging interval, target-duration interval calculation, start mode (`immediate`, `manual` delay, `timer` scheduled local start), 13-byte trip number, 100-byte trip description, RC-5+ LCD screen display auto-off timeout (`15s`, `30s`, `45s`, `60s`, `Always On` with on-the-fly standalone write), reusable shared profiles, Quick Reset (preserving current hardware settings), workstation clock/timezone synchronization, and post-format read-only verification.
  - Cold-chain telemetry KPI cards prominently placed at the top (`Total Sessions`, `Total Records`, `Temp Range`, `Latest Import`) with the refresh action inline with the navigation tabs.
  - Dual desktop/mobile table representation: full 9-column `DataTable` on desktop and touchscreen-friendly responsive card list on mobile (eliminating horizontal clipping).
  - Dedicated tabbed Graph View with full-width `ZoomableTimeChart` (dual-axis zoom & pan), hardware Marked events (`M` flag) triangle overlay and accessible `<details>` list, active session pills, date range windowing, and per-session summary stats table with direct "View Raw" action links.
  - Dedicated single-session Raw Data log viewing and CSV file export at `/datalogger-records/:id`.
  - Technical reference (USB HID protocol, RC-5+ configuration & Quick Reset, firmware `0x38` quirks, Linux `udev` rules, schema, API): [`docs/datalogger.md`](docs/datalogger.md).
  - **Thermal map (`/datalogger?tab=thermal`)** opens the floor or volume viewer. Use **Edit layout** to draw the room, partitions, and sensor positions, or to import/export a geometry-only version-1 `room-layout.json`.
  - **Assign sessions** maps saved Data Logger sessions to sensors without modifying stored readings. To add readings, use the existing Data Logger **Import** tab and save them as a session first.
  - **Load Selected** opens the graph and makes the same fetched readings available for sensor assignment. The thermal map prepares its sources only when opened.
  - The map keeps a shared 1×, 10×, or 60× timeline and a fixed observed Celsius range. Spatial estimates use physical 3D distance; partitions are visual only. Geometry, assignments, and playhead survive switching Data Logger tabs. Layout editing and numeric readings still work without WebGL 2.
- **Interactive Modern UI & API Docs**:
  - Single-Page Application built with SolidJS, Vite, Tailwind CSS v4, and Kobalte / SolidUI primitives.
  - Light, Dark, and System color themes with uniform status palettes.
  - **Indonesian & English Multi-Language Support**:
    - Powered by `@solid-primitives/i18n` with type-safe dictionaries (`web/src/i18n/`).
    - Defaults to Bahasa Indonesia (`id`) to serve Indonesian warehouse staff, with full English (`en`) support.
    - Instant language switching via the header dropdown toggle (`LanguageToggle`) and dedicated Settings card.
    - Per-user locale preference persistence in `localStorage` (`warehouse-ui-locale:<email>`) and embedded SQLite database (`users.locale` via `PUT /api/v1/user/locale`).
    - Status badge text localizes dynamically while preserving exact status color mapping.
  - Dedicated views for Dashboard, Orders, Items, Customer View, Customer Detail, Customer Aliases, Area Map, Delivery Flow, Barcode Printer, Shipping Labels, Data Logger, Sync Manager, Search, Settings, User Management, and Role Management.
  - **Interactive NTB Coverage & Client Map (`/areas`)**:
    - Read-only MapLibre GL JS map rendering official NTB Kabupaten/Kota administrative boundaries and plotted client coordinate dots (with automatic circular spider-offset for co-located facility units) over a first-party disk-cached basemap proxy (`Theme` CARTO Dark/Light, `Street` OSM, and `Satellite` Esri).
    - Hovering a region displays area order/customer/item totals and status breakdown; hovering a client dot takes priority and reveals client fulfillment metrics and optional click-through to filtered orders.
    - The selected area's Top Customers appear directly below the map, before Regional Coverage. On mobile, a link below the map jumps to those results when customer access is available.
    - Manual coordinate entry (smart `"lat, lng"` paste or interactive pin-dropper) inside `/customers` and `/customer-aliases` persisted in SQLite (`customer_locations`) across spreadsheet syncs and database clears, with optional `locations` backup in alias JSON export/import.
    - Configurable disk tile cache (`MAP_TILE_CACHE_DIR`, `MAP_TILE_CACHE_TTL`, `MAP_TILE_CACHE_MAX_SIZE_MB`) with oldest-first eviction, offline stale fallback, and non-destructive soft invalidation from `/settings`.
  - Smooth page transitions, staggered card entrances, and standardized table shimmer skeletons.
  - Order detail view featuring direct Google Sheets row linking (`range=A{row_index}`), dedicated shipment lead time metrics, interactive hover/focus tooltips for item notes, and multi-column client-side sorting.
  - Standardized `DataTable` presentation shell with unified comfortable density (`px-3 py-3` cells, `h-11 px-3` headers) and responsive horizontal overflow.
  - Streamlined expandable order rows on the Orders page with an embedded 5-column line items tray (`#`, `Item Name`, `Progress`, `Status Order`, `Status Barang`), progress bar with `sent / ordered` count, and row-level navigation to order details.
  - Cohesive order-level cancellation status dominance (orders are marked `BATAL` only when every line item is cancelled; mixed orders preserve active priority) synchronized across Orders list, Dashboard, Order Detail, and order status filter.
  - Calculated workday lead time engine with date-effective schedule history managed with workday grants (`workday_policies`), immediate stored record recalculation, and chronological audit trail.
  - Compact delivery date presentation across Items and Order Detail using per-shipment secondary badges with unit-free quantities (`DD/MM/YYYY (qty)`). Delivery Timeline features a normalized date column (`YYYY-MM-DD`) with strict calendar validation, chronologically sorted with invalid entries last, and a dedicated Delivered Qty column before Delivery Progress. Order Detail and Delivery Timeline display sent/ordered counts with item units beneath progress bars.
  - Mobile-responsive layout: viewport-constrained flex shell, auto-dismissing mobile navigation drawer, reflowing search and filter toolbars, and phone-fitted modals and dialogs.
  - The sidebar shows permitted destinations under Overview, Operations, Customers & Areas, Tools, and Administration. The same access rules apply to desktop, icon rail, mobile drawer, and deep links. The footer shows status for `sync:read`, a manual sync button for `sync:trigger`, and configuration-dependent freshness color only with `system:read`.
  - OpenAPI 3.1 specification at `/openapi.json` and interactive Scalar documentation at `/docs`.
- **PostHog OpenTelemetry Backend Logging & Frontend Correlation**:
  - Exports structured OpenTelemetry (OTLP/HTTP) wide events from `warehouse-server` to PostHog (`/i/v1/logs`) covering HTTP API/auth requests, recovered panics, worker sync runs, Accurate session persistence errors, and server lifecycle events. Defaults to a zero-overhead no-op when `POSTHOG_API_KEY` (and `VITE_POSTHOG_KEY`) is unset.
  - Correlates frontend and backend logs, Error Tracking exceptions, Person profiles, and Session Replays end-to-end via W3C `traceparent`, `X-Request-Id`, `X-Trace-Id`, `X-PostHog-Session-Id`, `X-PostHog-Distinct-Id`, and `X-PostHog-Window-Id`.
---

## Architecture Overview

```
                      +-----------------------------+
                      |     Remote Data Source      |
                      |  - Google Sheets API v4     |
                      |  - Local Fallback CSV       |
                      +--------------+--------------+
                                     |
                                     v
+------------------------------------+------------------------------------+
| pkg/parser: Ingestion & Deserialization                                 |
| - ParseSheetWithAliases / ParseCSVWithAliases                           |
| - Deserializes spreadsheet rows into model.RawOrderRow                  |
| - Applies customer alias overrides                                      |
+------------------------------------+------------------------------------+
                                     |
                                     v
+------------------------------------+------------------------------------+
| pkg/normalizer: Normalization & Grouping                                |
| - Forward-fills Tanggal, Customer, and Area over empty cells            |
| - Regex extracts e-catalog codes (EP-[A-Z0-9]+)                         |
| - Normalizes regional variants (e.g. 'Lotim' -> 'Lombok Timur')         |
| - Parses shipment strings: 'DD/MM/YYYY (qty)' into Delivery entries     |
| - Groups sequential rows into model.Order (ORD-0001)                    |
+------------------------------------+------------------------------------+
                                     |
                                     v
+------------------------------------+------------------------------------+
| pkg/storage: SQLite / PostgreSQL Mirror Engine                           |
| - SyncMirror(): Atomic transaction (DELETE + batch INSERT)              |
| - User management, customer aliases, and historical sync logs           |
+------------------------------------+------------------------------------+
       ^                             |                             ^
       |                             v                             |
+------+--------------+      +-------+-------------+        +------+------+
| pkg/worker: Worker  |      | pkg/api: HTTP API   | <----+ | web/src: UI |
| - Periodic loop     |      | - Fiber v3 + Huma v2|  SSE   | SolidJS SPA |
| - Work-hours check  |      | - Scalar docs /docs | Events | Tailwind v4 |
| - SSE broadcasting  |      | - Google OAuth+RBAC |        | Kobalte     |
+---------------------+      +---------------------+        +-------------+
```

---

## Configuration

Copy `.env.example` to `.env` and adjust settings:

```bash
cp .env.example .env
```

### Generating a Persistent `JWT_SECRET`

When authentication is enabled (`GOOGLE_CLIENT_ID` is set), the backend signs user session cookies using HMAC-SHA256 with `JWT_SECRET`.

- **Why set this**: If `JWT_SECRET` is left blank, the application automatically generates a random 32-byte secret in memory at boot. However, **all active user sessions will be invalidated whenever the server restarts**.
- **Recommendation**: Generate a secure 32-byte hex string (64 characters) and save it in `.env`.

Use any of the following commands to generate a key:

```bash
# Using OpenSSL (macOS / Linux)
openssl rand -hex 32

# Or using Python 3
python3 -c "import secrets; print(secrets.token_hex(32))"

# Or using Node.js
node -e "console.log(require('crypto').randomBytes(32).toString('hex'))"
```

Paste the output into `.env`:

```env
JWT_SECRET=4c28f9a3e2185d99b104c8f9b9739a76d8b3c20e14a8e57f123d567890abcdef
```

To automatically generate and append it to `.env`:

```bash
sed -i "s|^JWT_SECRET=.*|JWT_SECRET=$(openssl rand -hex 32)|" .env
```
### Private Google Sheets connection

Enable the Sheets API and create a separate Google Web OAuth client. Consent uses Google Identity Services' popup code flow, so no redirect URL is configured: add each address users open the app on (for example `https://warehouse.example.com`, or `http://localhost:3000` in development) under the client's **Authorized JavaScript origins**. Set the three `SHEETS_OAUTH_*` variables below, `GOOGLE_CLIENT_ID` for Warehouse sign-in, and the deployment's default bare `SPREADSHEET_ID`. Generate the encryption key with `openssl rand -hex 32` and keep it stable across restarts and database moves. Until these are set, the Settings card still appears for operators with `sheets_connection:configure`: it says the connection is not set up, lists the missing variable names (never values), and names the legacy source sync uses meanwhile (service account, API key, or CSV). The server logs the same at startup.

In Settings, an operator with `sheets_connection:configure` and `sync:trigger` connects a Google account with Viewer access to the configured file. Google's consent opens in a popup and the page never navigates away. The browser prepares a one-use, session-bound attempt ahead of the click (`POST /api/v1/sheets-connection/start`) so the popup opens inside the click, and posts the returned code to `POST /api/v1/sheets-connection/complete`. The server exchanges the code with the page origin as `redirect_uri`, as Google requires for popup codes. These requests must carry `X-Requested-With: XmlHttpRequest` and a same-site `Origin` (checked via `Sec-Fetch-Site`, or against the request's own scheme and host). Google issues a refresh token only on an account's first consent. When none arrives, the saved one is reused only after refreshing it proves the needed scopes and access. Otherwise the operator is told to remove the app under the Google account's third-party connections and connect again. This shared authorization is independent of Warehouse sign-in; it persists after sign-out and requests a sync immediately after connection. The application requests `spreadsheets.readonly`, which permits the consenting account to read its accessible spreadsheets; a dedicated Viewer shared only on the target file limits exposure. External OAuth apps in Testing typically expire refresh grants after seven days; use an internal Workspace app or a production consent app with any required verification for durable access. See [Google's web-server OAuth guide](https://developers.google.com/identity/protocols/oauth2/web-server) and [Sheets scopes](https://developers.google.com/workspace/sheets/api/scopes).

The same Settings card selects the spreadsheet. Paste a browser link (`https://docs.google.com/spreadsheets/d/<id>/edit?gid=…`) or a bare ID; the input is validated locally and, after a short pause (or Enter/blur), access is checked with the saved grant: metadata, the configured `SHEET_NAME` tab, and non-empty header rows. Nothing is stored until **Save spreadsheet** is clicked; the server verifies again before saving and then requests a sync. When not yet connected, the chosen spreadsheet travels with the consent attempt and is saved together with the grant only if verification with the new authorization succeeds. The selection is stored in `app_settings` (`sheets_spreadsheet_id`), survives disconnect, `SyncMirror`, and database clear, and choosing the `SPREADSHEET_ID` value clears the override. After connection, the card lists the spreadsheet's available tabs so staff can choose the order and optional purchase-order tabs. Saving tab names uses the existing encrypted grant, never opens Google consent again, verifies non-empty headers, and queues a sync; a server-check spinner is shown while the tab list loads and failed checks leave the prior selection active.

**Excel (.xlsx) files in Drive.** Staff can keep editing an uploaded `.xlsx` (the file Google Sheets opens in Office compatibility mode) without converting it. The Sheets API cannot read such files, so the app detects them from the pasted Sheets link without extra permission and then asks only for what is needed. **Grant file access** runs incremental consent (`include_granted_scopes=true`) for the non-sensitive `drive.file` scope. Google's file picker then opens, showing only that file, and the operator confirms it. The check then downloads the workbook through the Drive API and validates the configured tabs and headers before **Save**. Native Google Sheets never trigger the extra scope. Each sync downloads the workbook once and reads both the order and purchase-order tabs from it. Date cells are read as displayed, with Excel's built-in short date rendered as `dd/mm/yyyy`. Workbooks are capped at 64 MiB, and legacy `.xls` files are unsupported. The picker receives a short-lived access token from `POST /api/v1/sheets-connection/picker-session`; the refresh token never leaves the server. The picker's app ID is the Cloud project number, the numeric prefix of `SHEETS_OAUTH_CLIENT_ID`. To enable this path, turn on the **Google Drive API** and **Google Picker API** in the OAuth client's project, list `drive.file` on the consent screen (users only see it when asked), and optionally set `SHEETS_PICKER_API_KEY` if your project's picker requires a browser key. Re-uploading the workbook as a *new* Drive file changes its ID, so it must be selected again; Drive's *Replace existing file* keeps the ID.

OAuth mode never falls back to service-account, API-key, or CSV data when disconnected or invalid. Existing mirrored data remains intact. Disconnect stops future syncs and revokes the stored authorization at Google, so the next consent issues a fresh refresh token. The mirror and the selected spreadsheet are kept. Losing the encryption key or changing the OAuth client ID requires reconnecting; changing the spreadsheet does not. With all three OAuth settings blank, existing source selection remains unchanged.

### Environment Variables Reference

| Variable | Default | Description |
| :--- | :--- | :--- |
| `SERVER_PORT` / `PORT` | `8080` | HTTP daemon listening port. |
| `DB_PATH` | `data/warehouse.db` for SQLite; empty for PostgreSQL | SQLite database path, or explicit source file for a PostgreSQL import. Blank it after cutover to remove the source requirement. |
| `DB_DRIVER` | `sqlite` | Database engine: `sqlite` or `postgres`. |
| `DATABASE_URL` | empty | PostgreSQL connection URL; required for `postgres`, must be empty for `sqlite`. Not exposed through the API. |
| `SYNC_INTERVAL` | `15m` | Background polling interval (`15m`, `1h`, `30s`). |
| `SYNC_WORK_HOURS_START` | `08:00` | Sync window start time (`HH:MM`, 24-hour). |
| `SYNC_WORK_HOURS_END` | `17:00` | Sync window end time (`HH:MM`, 24-hour). |
| `SYNC_TIMEZONE` | `Asia/Makassar` | Timezone for work-hours evaluation (UTC+8). |
| `SYNC_BYPASS_WORK_HOURS_ON_FIRST_SYNC` | `true` | Runs an immediate initial sync on boot if DB is empty. |
| `SPREADSHEET_ID` | *(demo sheet)* | Remote Google Sheet ID. In OAuth mode this is the default, overridable in Settings. |
| `SHEET_NAME` | `PESANAN` | Deployment-default order tab; staff can choose another available tab in Settings after connection. |
| `GOOGLE_APPLICATION_CREDENTIALS` | `""` | Path to Google Service Account JSON key. |
| `GOOGLE_API_KEY` | `""` | Google Cloud API key for public sheet access. |
| `CSV_FALLBACK_PATH` | `testdata/orders_sample.csv` | Local fallback file when remote source is unavailable. |
| `GOOGLE_CLIENT_ID` | `""` | Google OAuth 2.0 Web Client ID. Leave blank to disable auth. |
| `SHEETS_OAUTH_CLIENT_ID` | `""` | Separate Google Web OAuth client ID for the shared Sheets connection. |
| `SHEETS_OAUTH_CLIENT_SECRET` | `""` | Sheets OAuth client secret; never exposed through the API. |
| `SHEETS_OAUTH_ENCRYPTION_KEY` | `""` | Stable 64-character hex key for encrypted authorization records. |
| `SHEETS_PICKER_API_KEY` | `""` | Optional browser API key for Google's file picker, used only when an Excel file is selected. |
| `JWT_SECRET` | `""` | HMAC-SHA256 signing key (auto-generates random 32-byte key if unset). |
| `SUPERADMIN_EMAILS` | `""` | Comma-separated recovery accounts with implicit superadmin access. At least one nonblank entry is required when `GOOGLE_CLIENT_ID` is set. |
| `ACCURATE_PROVIDER` | `""` | Accurate Online provider (`"official"`, `"web"`, or empty/disabled). |
| `ACCURATE_EMAIL` | `""` | User email for Accurate web automation provider. |
| `ACCURATE_PASSWORD` | `""` | User password for Accurate web automation provider (never logged or persisted). |
| `ACCURATE_API_TOKEN` | `""` | Accurate Online API Bearer token for official provider. |
| `ACCURATE_API_SIGNATURE_SECRET` | `""` | Optional HMAC-SHA256 signature secret for official API request signing. |
| `POSTHOG_API_KEY` | `""` | PostHog project token for OTLP backend logging (falls back to `VITE_POSTHOG_KEY`; leave blank to disable). |
| `POSTHOG_HOST` | `https://us.i.posthog.com` | PostHog host or OTLP logs URL (falls back to `VITE_POSTHOG_HOST`). |
| `POSTHOG_SERVICE_NAME` | `warehouse-parser-api` | OpenTelemetry `service.name` attribute (falls back to `OTEL_SERVICE_NAME`). |
| `POSTHOG_ENVIRONMENT` | `production` | OpenTelemetry `deployment.environment` attribute (falls back to `APP_ENV`). |
| `POSTHOG_LOG_LEVEL` | `info` | Minimum exported backend log level (`debug`, `info`, `warn`, `error`). |
| `MAP_TILE_CACHE_DIR` | `data/maptiles` | Disk directory for first-party cached map basemap tiles (`/data/maptiles` in Docker). |
| `MAP_TILE_CACHE_TTL` | `720h` | Maximum age before cached map tiles lazily revalidate (`0` disables age-based expiry). |
| `MAP_TILE_CACHE_MAX_SIZE_MB` | `512` | Maximum disk cache size in MiB before oldest-first eviction (`0` disables size limit). |
| `MAP_CARTO_API_KEY` | `""` | Optional CARTO Basemaps API key appended server-side (`?key=`) for CARTO Dark/Light tiles (falls back to OSM when unset; never exposed to browser). |
| `MAP_OSM_API_KEY` | `""` | Optional API key appended server-side (`?key=`) to OpenStreetMap tile requests (never exposed to browser). |
| `MAP_ESRI_API_KEY` | `""` | Optional ArcGIS token appended server-side (`?token=`) to Esri World Imagery satellite tile requests (never exposed to browser). |

---

## Deployment & Setup

### Database engines and schema upgrades

SQLite remains the default. Before starting the daemon, initialize or upgrade its database with `warehouse-server db up` (or `go run ./cmd/warehouse-server db up` from the repository root). Startup validates the file and schema without creating or adopting it. PostgreSQL is opt-in: set `DB_DRIVER=postgres` and `DATABASE_URL` to a `postgres://` or `postgresql://` URL with the required TLS options. A blank `DB_PATH` selects PostgreSQL alone; a nonblank path identifies a SQLite import source. Use a dedicated empty schema selected by the connection's `search_path`. The application rejects nonempty unversioned PostgreSQL schemas and never falls back to SQLite.

For SQLite-to-PostgreSQL cutover, stop the daemon, all SQLite writers, and all target writers. Back up SQLite with its WAL using SQLite's backup mechanism or a stopped-database copy. First run `DB_DRIVER=sqlite DATABASE_URL= DB_PATH=<source> warehouse-server db up` with the matching binary to upgrade the source. Then configure PostgreSQL and the same explicit source path and run `warehouse-server db up` before starting the daemon. The target must be empty or contain only unmodified application seeds; the importer never merges or clears occupied data. Schema migrations commit before import, so a failed import can be retried. The transactional import marker makes successful reruns idempotent; while `DB_PATH` remains configured, startup requires the same intact source and marker. Once cutover is verified, blank `DB_PATH` and keep the backup independently. PostgreSQL is authoritative; switching back does not replay its writes, and the worker may refresh the copied order mirror on first sync.

Stop all writers before running one operator schema command at a time:

```bash
warehouse-server db status
warehouse-server db up
warehouse-server db down 1
```

`status` is read-only; `up` applies pending versions; `down` targets a version no lower than the protected baseline 1. A versioned database must match the binary before serving; use `db up` for an older schema or a matching binary for a newer one. Each migration commits its schema, data, and version together; earlier versions remain committed if a later migration fails. Downgrading schema does not restore discarded data or reconstruct the pre-versioned SQLite schema. For recovery restore a verified stopped-database/WAL-aware backup with its matching binary.

PostgreSQL application writes serialize with transaction advisory lock `417672133`; external SQL writers must acquire the same lock for coordinated writes. This does not provide worker leadership: do not assume only one instance will run background synchronization. PostgreSQL contract tests use disposable per-test schemas when `WAREHOUSE_TEST_POSTGRES_URL` is set; CI supplies PostgreSQL 17.

### Upgrading an Existing Authenticated Installation

1. Stop the old service and any other process writing to its SQLite database. Back up with the SQLite backup mechanism, or copy the stopped database together with its WAL if present. Keep the corresponding pre-upgrade binary.
2. Verify that `SUPERADMIN_EMAILS` contains at least one recoverable Google account. Without a nonblank entry the new daemon refuses to start before opening SQLite.
3. Start the new daemon. The one-time migration preserves profiles and locales. Only legacy roles that normalize to `user`, `admin`, or `superadmin` become `user` with no grants; all other values become pending guests. Only configured superadmin identities retain implicit access. On later restarts, assignments and grants are preserved.
4. Sign in as a configured superadmin, open **User Management**, and assign your first `admin`. Then provision `user` or create custom roles in **Role Management**. To roll back, restore the pre-upgrade database and binary together; do not run the old binary against the migrated database.

For local development with authentication explicitly disabled, no recovery account is required. Keep that mode off on deployments serving untrusted clients.

### 1. Using Docker Compose (Recommended)

The easiest way to run the full server with persistent storage:

```bash
# 1. Prepare environment variables
cp .env.example .env
# Edit .env with your Google API Key, OAuth Client ID, or Spreadsheet ID

# 2. Start services
docker compose up -d

# 3. View logs
docker compose logs -f
```

Compose runs the image CI publishes to `ghcr.io/awang-karisma/cim-warehouse-parser` instead of building locally, so the sidebar shows the real version and commit. `IMAGE_TAG` selects it: `latest` (stable releases from `main`, the default), `dev` (prereleases from `dev`), or a pinned version such as `0.10.0`. Both services use the same tag and pull on every `up`, so redeploying picks up a moving tag's newest build. If the GHCR package is private, run `docker login ghcr.io` (or add the registry in your deployment tool) first. To build from your checkout instead, uncomment `build: .` in both services and run `WAREHOUSE_IMAGE=warehouse-parser IMAGE_TAG=local PULL_POLICY=build docker compose up -d`.

`warehouse-migrate` runs `warehouse-server db up` against the configured database and exits before `warehouse-server` starts. The container maps `/app/data` to the `/data` volume, so the default SQLite path remains persistent. For an existing deployment or cutover, set the final database environment (including `DB_PATH=/data/warehouse.db` when importing from the volume), then run `docker compose stop warehouse-server`, `docker compose run --rm warehouse-migrate`, and, only after both succeed, `docker compose up -d warehouse-server`. Other source paths must exist in both containers. Do not rely on an already-completed migration container being rerun. Stop other writers and back up the database before deployment.

Access the application at `http://localhost:8080`.

### 2. Using Prebuilt Container Images (GitHub Container Registry)

Prebuilt multi-arch images (`linux/amd64`, `linux/arm64`) are published via GitHub Container Registry:

```bash
# Run bundled image (Server + Embedded Frontend UI)
docker run -d \
  --name warehouse-server \
  -p 8080:8080 \
  -v warehouse_data:/data \
  -e GOOGLE_API_KEY="AIzaSy..." \
  -e SPREADSHEET_ID="<YOUR_SHEET_ID>" \
  -e GOOGLE_CLIENT_ID="<CLIENT_ID>.apps.googleusercontent.com" \
  -e JWT_SECRET="<YOUR_32_BYTE_HEX_SECRET>" \
  -e SUPERADMIN_EMAILS="admin@example.com" \
  ghcr.io/awang-karisma/warehouse-parser:latest

# Or run headless API image (API only, no frontend)
docker run -d \
  --name warehouse-api \
  -p 8080:8080 \
  -v warehouse_data:/data \
  ghcr.io/awang-karisma/warehouse-parser:latest-standalone
```

| Tag | Bundled image | Standalone image | Moves on |
| :--- | :--- | :--- | :--- |
| Exact release | `X.Y.Z` | `X.Y.Z-standalone` | Never (immutable) |
| Stable minor line | `X.Y` | `X.Y-standalone` | Every stable release on `main` |
| Latest stable | `latest` | `latest-standalone` | Every stable release on `main` |
| Latest prerelease | `dev` | `dev-standalone` | Every prerelease on `dev` (`linux/amd64` only) |

Pin `X.Y.Z` (or `X.Y`) in production so a restart never pulls an unreviewed upgrade.

### 3. Local Development Setup

#### Prerequisites
- **Go**: `1.27+` (Air and Hivemind are tracked as Go module tools in `go.mod`)
- **Node.js**: `22+`
- **pnpm**: `12+` (`corepack enable pnpm`)

#### Run Development Environment

Run both the backend (Air live reload) and frontend (Vite dev server) concurrently under Hivemind process supervision:

```bash
# Runs Hivemind via `go tool hivemind Procfile.dev` (Go backend on :8080 + Vite on :3000)
make dev
```

Open `http://localhost:3000`. Vite automatically proxies API requests (`/api`, `/auth`, `/health`) to the Go backend on `http://localhost:8080`.

#### Running Services Individually

```bash
# Run backend only with Air live reload
make dev-backend
# or: make dev-server

# Run frontend only (Vite dev server)
make dev-frontend
# or: cd web && pnpm dev
```

#### Build Server with Embedded Frontend Assets
```bash
# Builds web/dist and compiles standalone static binary into bin/warehouse-server
make embed

# Run the single binary
./bin/warehouse-server
```

---

## Releases

Versions follow [Semantic Versioning](https://semver.org/) and are computed from [Conventional Commits](https://www.conventionalcommits.org/) by [semantic-release](https://semantic-release.gitbook.io/) ([`release.config.mjs`](release.config.mjs)). The release tooling has its own root `package.json`; the application frontend stays in `web/`.

### Publish a release

Push to `dev`. The [workflow](.github/workflows/release.yml) runs Go vet and tests plus the frontend typecheck and build, plans a prerelease (`X.Y.Z-dev.N`), builds both Docker images by digest, and only then tags them (`X.Y.Z[-standalone]`, `dev[-standalone]`), commits `CHANGELOG.md`, tags `vX.Y.Z-dev.N` and publishes a GitHub prerelease. It keeps one open `dev` → `main` pull request listing pending commits. Merge it with **Create a merge commit** (not squash or rebase) to publish the stable release, which also moves `X.Y` and `latest` and fast-forwards the stable tag back into `dev`. Run `git pull --ff-only` on `dev` before starting more work.

Release rules: `!` or `BREAKING CHANGE:` → major; `feat` → minor; `fix`, `perf`, `revert` and `chore(deps)` → patch. Other commits (`docs`, `ci`, `refactor`, `test`, `chore`) do not release, build images or move tags on their own. A manual **Run workflow** with no releasable commits builds images tagged only `0.0.0-build.g<sha>[-standalone]`. Pull request runs only verify. Local builds report version `dev`. CI and `make` inject the release version, commit and build date into both the Go binary (ldflags) and the frontend bundle (Vite `define`, `web/scripts/build-info.mjs`). The sign-in page, pending-approval page and sidebar footer show the frontend build (`vX.Y.Z`; hover for build mode, commit and date); **Settings → Server Runtime Information** shows the server's version, commit and build date from `GET /api/v1/system`.

### One-time repository setup

1. Keep both `dev` and `main`. Enable **Allow merge commits** and disable **Automatically delete head branches**.
2. For protected branches or required checks, add the Actions secret `REPOSITORY_PUSH_ACCESS`: a fine-grained token limited to this repository with **Contents** and **Pull requests** read/write (plus **Workflows** write if a backmerge carries workflow changes), allowed to push release commits to both branches and create `v*` tags. Without it the built-in `GITHUB_TOKEN` works on unprotected branches once **Settings → Actions → General → Allow GitHub Actions to create and approve pull requests** is enabled; its pushes do not start new workflow runs.
3. Give this repository's Actions write access to its GHCR package.

Releases continue from the existing `v0.9.0` tag; no baseline tag is needed.

---

## API & Permission Reference

`/auth/me` and the Google callback return the current `user` with an effective role and sorted `permissions` (`[]` for no grants, `["*"]` for implicit administrators). Both responses are non-cacheable. `/auth/me` is available to pending guests. Health, API docs, legal pages, and static assets are public. Signed-in self-service `PUT /api/v1/user/locale` does not need a business grant.

Business endpoints are under `/api/v1`. A slash-separated pair of methods and capabilities below maps in order; `+` requires both capabilities.

| Endpoint | Method | Permission |
| :--- | :--- | :--- |
| `/stats`, `/dashboard/*` | GET | `dashboard:read` |
| `/orders`, `/orders/{id}` | GET | `order:read` (includes line items) |
| `/items`; `/items/export` | GET | `item:read`; export also requires `item:export` |
| `/purchase-orders` | GET | `purchase_order:read` |
| `/customers`, `/customers/{name}`; `/areas` | GET | `customer:read`; `area:read` |
| `/customers/location` | PUT | `alias:write` (coordinates and/or delivery address/recipient) |
| `/sender-info` | GET / PUT | `shipping:print` or `system:read` / `system:read` |
| `/map-tiles/config`, `/map-tiles/{provider}/{z}/{x}/{y}` | GET | Any of `area:read`, `customer:read`, `alias:read`, `alias:write` |
| `/admin/map-tiles/invalidate` | POST | `system:read` |
| `/customer-aliases`; `/customer-aliases/{alias}` | GET / PUT / DELETE | `alias:read` / `alias:write` / `alias:delete` |
| `/customer-aliases/import`; `/customer-aliases/export` | POST / GET | `alias:import` (includes bulk replacement) / `alias:read` + `alias:export` |
| `/deliveries`, `/deliveries/stats` | GET | `timeline:read` |
| `/status`, `/sync/history`, `/sync/events` | GET | `sync:read` (the stream rechecks before sending events) |
| `/sync`; `/admin/clear-database` | POST | `sync:trigger`; `database:clear` |
| `/sheets-connection` | GET / DELETE | `sheets_connection:configure` |
| `/sheets-connection/start`, `/sheets-connection/complete` | POST | `sheets_connection:configure` and `sync:trigger` |
| `/sheets-connection/spreadsheet/check`; `/sheets-connection/spreadsheet`, `/sheets-connection/picker-session` | POST; PUT, POST | `sheets_connection:configure`; `sheets_connection:configure` and `sync:trigger` |
| `/sheets-connection/sheets` | GET / PUT | `sheets_connection:configure`; PUT also requires `sync:trigger` and saves verified order/purchase-order tabs without reauthentication |
| `/system`, `/config` | GET | `system:read` |
| `/workday-policies` | GET / PUT | `workday:read` / `workday:update` |
| `/delivery-flow/candidates`, `/delivery-runs`, `/delivery-runs/{id}` | GET | `delivery:read` |
| `/delivery-runs`; `/delivery-runs/{id}` | POST / PUT / DELETE | `delivery:create` / `delivery:update` / `delivery:delete` |
| `/delivery-runs/{id}/status`, `/delivery-runs/{id}/driver` | PATCH | `delivery:update` |
| `/delivery-runs/{id}/items/{item_id}/pick` | PATCH | `delivery:pick` |
| `/delivery-drivers`, `/delivery-drivers/{id}` | GET / POST / PUT / DELETE | `driver:read` / `driver:create` / `driver:update` / `driver:delete` |
| `/page-designs`, `/page-designs/{id}` | GET / POST / PUT / DELETE | `design:read` / `design:create` / `design:update` / `design:delete` |
| `/label-layout-presets`, `/label-layout-presets/{id}` | GET / POST / PUT / DELETE | `preset:read` / `preset:create` / `preset:update` / `preset:delete` |
| `/shipping-labels` (UI) | — | `shipping:print` |
| `/accurate/*` | GET | `accurate:read` |
| `/accurate/login`, `/accurate/database`, `/accurate/logout` | POST | `accurate:create`, `accurate:update`, `accurate:delete` respectively; all affect the shared connection |
| `/datalogger/sessions`, `/datalogger/sessions/{id}`, `/datalogger/sessions/{id}/records`; `/datalogger/records/batch` | GET; POST | `logger_session:read` |
| `/datalogger/sessions`; `/datalogger/sessions/{id}/name`; `/datalogger/sessions/{id}` | POST / PUT / DELETE | `logger_session:create` / `logger_session:update` / `logger_session:delete` |
| `/datalogger/profiles`, `/datalogger/profiles/{id}` | GET / POST / PUT / DELETE | `logger_profile:read` / `logger_profile:create` / `logger_profile:update` / `logger_profile:delete` |
| `/admin/users`; `/admin/users/{email}/role`; `/admin/users/{email}` | GET / PUT / DELETE | `user:read` / `user:create` (approval only) or `user:update` (assignment) / `user:delete` |
| `/admin/permissions`; `/admin/roles`, `/admin/roles/{id}` | GET; GET / POST / PUT / DELETE | `role:read`; `role:read` / `role:create` / `role:update` / `role:delete` |

`PUT /api/v1/workday-policies` returns only the saved `{policy}`. Update-only users choose a replacement schedule from an empty draft; history requires `workday:read`. If Settings is the only available operational workspace, `/` opens it.

`GET /api/v1/search` searches only categories covered by `order:read`, `item:read`, or `customer:read`. Explicit forbidden categories return 403; an all-category request still returns empty arrays and zero counts for excluded categories.

`POST /api/v1/admin/roles` and `PUT /api/v1/admin/roles/{id}` accept `{name, description, permissions}`. Supply `[]` to clear grants; `*` and unknown grants are not assignable. Role metadata and grants save atomically; roles with assignees cannot be deleted. User assignments accept `{role_id: number}` using IDs from the user directory (the approval target is the built-in `user`, ID 2). Role IDs are not reused after deletion. The list returns allowed target actions and assignable role IDs/names without requiring `role:read`.

The intermediate SQLite role-ID upgrade rebuilds parent and child tables in one transaction without disabling foreign keys, preserving assignments, grants, and any stored role-ID high-water mark.

The role management workspace at `/admin/roles` (`role:read`) uses a route-first, multi-page editor (`/admin/roles/:id` for role overview and `/admin/roles/:id/:surface` for each Warehouse Parser workspace surface). Administrators can switch or clone roles, inspect which sidebar pages a role unlocks via live visibility banners, apply delegation-safe bulk `Read`/`Full`/`None` actions per surface, resolve missing prerequisite grants (`item:export`, `alias:export`, `logger_device:write`) in one click, review elevated/destructive permissions, and save or delete roles atomically. Switching between surfaces for the same role preserves unsaved edits while switching roles guards against accidental loss.

Browser-local capabilities: `barcode:print` allows local label work; `logger_device:read` allows connecting and pulling readings; `logger_device:write` additionally allows hardware configuration/reset/format/display writes only with read access and an active connection. These control actions in this app, not use of hardware by other software.

Changing unrelated grants leaves an authorized USB logger connection and its pending verification intact. Barcode lookups and open drawers reset when the Accurate tenant changes; explicitly queued labels are unchanged. Session refresh rechecks the server's auth mode, and sync event writes cannot outlive session expiry.

The Go registry in `pkg/model/permission.go` owns the capability keys. After adding one, run `go generate ./pkg/model` to regenerate the TypeScript union and update the operation policy and role-editor locale copy. See [`docs/rbac.md`](docs/rbac.md) for the full architecture, file reference, and new page/subpage guide.

---

## Testing & Quality Assurance

```bash
# Run all Go unit and integration tests
make test

# Run Go tests with race detector
go test -race ./...

# Go formatting and vet
gofmt -s -w .
go vet ./...

# Frontend typecheck
cd web && pnpm exec tsc --noEmit

# Frontend production bundle check
cd web && pnpm run build
```

## Typed Error and Vocabulary Policy

- Reusable application failures use sentinel errors and `errors.Is`/`errors.As`. Wrapped upstream causes remain inspectable; duplicate delivery-driver names are identified by SQLite's unique-constraint code, not error-message text.
- Closed business vocabularies are owned by `pkg/model/vocabulary.go`, `pkg/accurate/vocabulary.go`, and `web/src/domain.ts`; storage query/response and spreadsheet status fields remain strings to preserve unknown external values and exact wire/database spellings.
- Frontend routes and sort directions are centralized in `web/src/routes.ts` and `web/src/utils/tableSorting.ts`.

---

## License

MIT
