import type {
	DashboardSummary,
	DashboardOperations,
	DashboardPressure,
	OrderStatusTrendResponse,
	OrderStatusChangesResponse,
  Stats,
  PaginatedOrders,
  Order,
  PaginatedItems,
  StatusResponse,
  SyncRecord,
  PaginatedSyncHistory,
  PaginatedCustomers,
  CustomerSummary,
  SenderInfo,
  AreaSummary,
  SearchResult,
  ConfigResponse,
  SystemResponse,
  SyncEvent,
  CustomerAliasesResponse,
  PaginatedDeliveries,
  DeliveryStats,
  UsersResponse,
  Role,
  RoleInput,
  WorkdayPoliciesResponse,
  AccurateStatus,
  AccurateDatabase,
  AccurateSearchItemsResult,
  AccurateSourceInfo,
  AccurateDocumentsResult,
  AccurateNormalizedItem,
  PageDesign,
  PageDesignsResponse,
  LabelLayoutPreset,
  LabelLayoutPresetsResponse,
  DeliveryCandidatesResponse,
  DeliveryDriver,
  DeliveryDriversResponse,
  DeliveryRun,
  DeliveryRunsResponse,
  DeliveryRunStatus,
  DataloggerSession,
  DataloggerRecord,
  DataloggerConfiguration,
  DataloggerProfile,
  DataloggerProfilesResponse,
  PurchaseOrderListResponse,
  MapTileConfigResponse,
} from './types';
import type { Permission } from './permissions.generated';
import { captureEvent, captureException, captureLog, normalizeApiPath, withCorrelationHeaders } from '~/posthog';

export class ApiError extends Error {
  status: number;
  requestId?: string;
  traceId?: string;
  constructor(message: string, status: number, requestId?: string, traceId?: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.requestId = requestId;
    this.traceId = traceId;
  }
}

function qs(params?: Record<string, string | number | boolean | undefined>): string {
  if (!params) return '';
  const searchParams = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== null && value !== '') {
      searchParams.set(key, String(value));
    }
  }
  return searchParams.toString();
}

let apiSession = new AbortController();
let onAuthorizationFailure: ((status: 401 | 403) => void) | undefined;

export function observeAuthorizationFailures(listener: (status: 401 | 403) => void) {
  onAuthorizationFailure = listener;
  return () => { if (onAuthorizationFailure === listener) onAuthorizationFailure = undefined; };
}

export function discardApiSession() {
  apiSession.abort();
  apiSession = new AbortController();
}

const SLOW_REQUEST_THRESHOLD_MS = 2000;

async function apiResponse(path: string, options?: RequestInit): Promise<Response> {
  const session = apiSession.signal;
  const signal = options?.signal ? AbortSignal.any([session, options.signal]) : session;
  const method = (options?.method ?? 'GET').toUpperCase();
  const endpoint = normalizeApiPath(path);
  const { headers, correlation } = withCorrelationHeaders(options?.headers);
  const startedAt = typeof performance !== 'undefined' ? performance.now() : Date.now();
  let res: Response;
  try {
    res = await fetch(path, { ...options, headers, signal });
  } catch (err) {
    if (!signal.aborted) {
      const durationMs = Math.round((typeof performance !== 'undefined' ? performance.now() : Date.now()) - startedAt);
      const online = typeof navigator !== 'undefined' ? navigator.onLine : undefined;
      captureException(err, {
        source: 'api_network',
        endpoint,
        method,
        duration_ms: durationMs,
        online,
        request_id: correlation.requestId,
        trace_id: correlation.traceId,
        span_id: correlation.spanId,
      });
      captureLog({
        level: 'error',
        body: `${method} ${endpoint} network failure`,
        correlation,
        attributes: {
          event: 'api.request.network_error',
          source: 'api_network',
          endpoint,
          method,
          duration_ms: durationMs,
          online,
          'error.message': err instanceof Error ? err.message : String(err),
        },
      });
    }
    throw err;
  }
  signal.throwIfAborted();
  const durationMs = Math.round((typeof performance !== 'undefined' ? performance.now() : Date.now()) - startedAt);
  const requestId = res.headers.get('X-Request-Id') || correlation.requestId;
  const traceId = res.headers.get('X-Trace-Id') || correlation.traceId;
  const resolvedCorrelation = { ...correlation, requestId, traceId };
  if (!res.ok) {
    const errorText = await res.text();
    let message = errorText;
    try {
      const parsed = JSON.parse(errorText);
      if (parsed?.detail) message = parsed.detail;
      else if (parsed?.error) message = parsed.error;
      else if (parsed?.title) message = parsed.title;
    } catch {}
    signal.throwIfAborted();
    if (res.status === 401 || res.status === 403) {
      // Accurate can reject its own shared credentials while the warehouse session remains valid.
      const upstreamAuth = res.status === 401 && path.startsWith('/api/v1/accurate/') && message !== 'authentication required';
      if (res.status === 403) {
        captureEvent('api_permission_denied', {
          endpoint,
          method,
          route: typeof window !== 'undefined' ? window.location.pathname : undefined,
          request_id: requestId,
          trace_id: traceId,
        });
        captureLog({
          level: 'warn',
          body: `${method} ${endpoint} 403`,
          correlation: resolvedCorrelation,
          attributes: {
            event: 'api.permission_denied',
            endpoint,
            method,
            'http.response.status_code': 403,
            duration_ms: durationMs,
          },
        });
      }
      onAuthorizationFailure?.(upstreamAuth ? 403 : res.status);
    }
    const apiErr = new ApiError(message || `HTTP ${res.status}: ${res.statusText}`, res.status, requestId, traceId);
    if (res.status >= 500) {
      captureException(apiErr, {
        source: 'api_server',
        endpoint,
        method,
        status: res.status,
        duration_ms: durationMs,
        request_id: requestId,
        trace_id: traceId,
        span_id: correlation.spanId,
      });
      captureLog({
        level: 'error',
        body: `${method} ${endpoint} ${res.status}`,
        correlation: resolvedCorrelation,
        attributes: {
          event: 'api.request.failed',
          source: 'api_server',
          endpoint,
          method,
          'http.response.status_code': res.status,
          duration_ms: durationMs,
          'error.message': apiErr.message,
        },
      });
    }
    throw apiErr;
  }
  if (durationMs > SLOW_REQUEST_THRESHOLD_MS) {
    captureEvent('api_slow_request', {
      endpoint,
      method,
      duration_ms: durationMs,
      request_id: requestId,
      trace_id: traceId,
    });
    captureLog({
      level: 'warn',
      body: `${method} ${endpoint} slow (${durationMs}ms)`,
      correlation: resolvedCorrelation,
      attributes: {
        event: 'api.request.slow',
        endpoint,
        method,
        'http.response.status_code': res.status,
        duration_ms: durationMs,
      },
    });
  }
  return res;
}

export async function apiFetch<T>(path: string, options?: RequestInit): Promise<T> {
  const session = apiSession.signal;
  const result = await (await apiResponse(path, options)).json() as T;
  session.throwIfAborted();
  return result;
}

export async function downloadFile(path: string, filename: string) {
  const session = apiSession.signal;
  const blob = await (await apiResponse(path)).blob();
  session.throwIfAborted();
  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = url;
  link.download = filename;
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), 0);
}
export type SheetsConnectionState = 'disabled' | 'not_connected' | 'connected' | 'reconnect_required';
/** Where sync reads orders while the Settings connection is disabled. */
export type SheetsFallback = 'service_account' | 'api_key' | 'csv';
export type SheetsConnectionStatus = {
  state: SheetsConnectionState; spreadsheet_id?: string; spreadsheet_is_default?: boolean; file_access?: boolean;
  /** When disabled: the environment variables still to set (names only). */
  missing?: string[];
  fallback?: SheetsFallback;
};
export const getSheetsConnection = () => apiFetch<SheetsConnectionStatus>('/api/v1/sheets-connection');
// Google's popup code flow: the custom header forces a CORS preflight, which the server pairs with an origin check.
const SHEETS_HEADERS = { 'Content-Type': 'application/json', 'X-Requested-With': 'XmlHttpRequest' };
export type SheetsAttempt = { client_id: string; state: string; expires_at: string };
/** Prepares a one-use popup consent bound to this session; fetch it before the click so the popup is not blocked. */
export const startSheetsConnection = () => apiFetch<SheetsAttempt>('/api/v1/sheets-connection/start', { method: 'POST', headers: SHEETS_HEADERS });
export type SheetsConnectResult = 'connected' | 'cancelled' | 'invalid_attempt' | 'sheet_unavailable' | 'authorization_failed'
  | 'excel_file' | 'file_access_granted' | 'file_access_denied' | 'reauthorization_required';
/**
 * Completes the popup consent. A spreadsheet (URL or ID) is verified with the new authorization and saved only on success;
 * `file_access` marks an incremental Drive per-file request, which never changes the spreadsheet.
 */
export const completeSheetsConnection = (body: { state: string; code?: string; error?: string; spreadsheet?: string; file_access?: boolean }) =>
  apiFetch<{ result: SheetsConnectResult }>('/api/v1/sheets-connection/complete', { method: 'POST', headers: SHEETS_HEADERS, body: JSON.stringify(body) });
export type SheetsPickerSession = { access_token: string; expires_at: string; app_id: string; developer_key?: string };
/** Issues a short-lived token for Google's file picker (requires Drive file access). */
export const getSheetsPickerSession = () => apiFetch<SheetsPickerSession>('/api/v1/sheets-connection/picker-session', { method: 'POST', headers: SHEETS_HEADERS });
export type SpreadsheetVerdict = 'ok' | 'not_found' | 'access_denied' | 'unsupported_format' | 'excel_requires_access' | 'excel_requires_pick' | 'missing_tab' | 'empty_header' | 'unavailable' | 'not_connected' | 'reconnect_required';
export type SpreadsheetVerification = { spreadsheet_id: string; title?: string; result: SpreadsheetVerdict };
/** Verifies access to a spreadsheet with the saved Sheets grant without saving it. */
export const checkSheetsSpreadsheet = (spreadsheet: string, signal?: AbortSignal) => apiFetch<SpreadsheetVerification>('/api/v1/sheets-connection/spreadsheet/check', {
  method: 'POST', headers: SHEETS_HEADERS, body: JSON.stringify({ spreadsheet }), signal,
});
/** Re-verifies a spreadsheet and saves it as the sync source only when the result is `ok`. */
export const saveSheetsSpreadsheet = (spreadsheet: string) => apiFetch<SpreadsheetVerification>('/api/v1/sheets-connection/spreadsheet', {
  method: 'PUT', headers: SHEETS_HEADERS, body: JSON.stringify({ spreadsheet }),
});
export type SheetsTabCatalog = {
  spreadsheet_id: string; title?: string; sheets: string[]; primary_sheet: string; purchase_order_sheet: string; result: SpreadsheetVerdict;
};
/** Lists tabs in the saved spreadsheet without starting OAuth. */
export const getSheetsTabs = () => apiFetch<SheetsTabCatalog>('/api/v1/sheets-connection/sheets');
/** Verifies and saves tab names with the existing grant; it never opens consent. */
export const saveSheetsTabs = (body: { primary_sheet: string; purchase_order_sheet: string }) => apiFetch<SheetsTabCatalog>('/api/v1/sheets-connection/sheets', {
  method: 'PUT', headers: SHEETS_HEADERS, body: JSON.stringify(body),
});
export async function disconnectSheetsConnection(): Promise<void> {
  const session = apiSession.signal;
  await apiResponse('/api/v1/sheets-connection', { method: 'DELETE', headers: { 'X-Requested-With': 'XmlHttpRequest' } });
  session.throwIfAborted();
}


export const getStats = () => apiFetch<Stats>('/api/v1/stats');

export const getDashboardSummary = (params: { from: string; to: string }) => {
  const query = qs(params);
  return apiFetch<DashboardSummary>(`/api/v1/dashboard/summary${query ? '?' + query : ''}`);
};

export const getDashboardOperations = () => apiFetch<DashboardOperations>('/api/v1/dashboard/operations');

export const getDashboardPressure = (params: { from: string; to: string }) => {
  const query = qs(params);
  return apiFetch<DashboardPressure>(`/api/v1/dashboard/pressure?${query}`);
};

export const getOrderStatusTrend = (params: { from: string; to: string }) => {
  const query = qs(params);
  return apiFetch<OrderStatusTrendResponse>(`/api/v1/dashboard/status-trend${query ? '?' + query : ''}`);
};


export const getDailyOrderStatusChanges = (params: { from: string; to: string }) => {
  const query = qs(params);
  return apiFetch<OrderStatusChangesResponse>(`/api/v1/dashboard/status-changes${query ? '?' + query : ''}`);
};

export const getOrders = (params?: {
  customer?: string;
  date?: string;
  tanggal?: string;
  area?: string;
  status?: string;
  order_number?: string;
	from?: string;
	to?: string;
  ecatalog_number?: string;
  sort?: string;
  order?: 'asc' | 'desc';
  limit?: number;
  offset?: number;
}) => {
  const query = qs(params);
  return apiFetch<PaginatedOrders>(`/api/v1/orders${query ? '?' + query : ''}`);
};

export const getOrderById = (id: string) => apiFetch<Order>(`/api/v1/orders/${encodeURIComponent(id)}`);

export const getItems = (params?: {
  customer?: string;
  nama_barang?: string;
  status_order?: string;
  status_barang?: string;
  status_barang_other?: boolean;
  ready_to_dispatch?: boolean;
  date?: string;
  tanggal?: string;
  order_number?: string;
  ecatalog_number?: string;
  sort?: string;
  order?: 'asc' | 'desc';
  limit?: number;
  offset?: number;
}) => {
  const query = qs(params);
  return apiFetch<PaginatedItems>(`/api/v1/items${query ? '?' + query : ''}`);
};

export const getStatus = () => apiFetch<StatusResponse>('/api/v1/status');

export const triggerSync = () =>
  apiFetch<{ status: string; message: string; record?: SyncRecord }>('/api/v1/sync', {
    method: 'POST',
  });

export const getSyncHistory = (params?: { limit?: number; offset?: number }) => {
  const query = qs(params);
  return apiFetch<PaginatedSyncHistory>(`/api/v1/sync/history${query ? '?' + query : ''}`);
};

export const getCustomers = (params?: { search?: string; area?: string; limit?: number; offset?: number }) => {
  const query = qs(params);
  return apiFetch<PaginatedCustomers>(`/api/v1/customers${query ? '?' + query : ''}`);
};

export const getCustomerByName = (name: string) =>
  apiFetch<CustomerSummary>(`/api/v1/customers/${encodeURIComponent(name)}`);

export const getAreas = () => apiFetch<{ total: number; areas: AreaSummary[] }>('/api/v1/areas');

export const search = (params: { q: string; type?: string; limit?: number }) => {
  const query = qs(params);
  return apiFetch<SearchResult>(`/api/v1/search${query ? '?' + query : ''}`);
};

export const getConfig = () => apiFetch<ConfigResponse>('/api/v1/config');

export const getSystemInfo = () => apiFetch<SystemResponse>('/api/v1/system');

export function subscribeSyncEvents(onEvent: (evt: SyncEvent) => void): EventSource {
  const es = new EventSource('/api/v1/sync/events');
  let consecutiveErrors = 0;
  es.addEventListener('open', () => {
    consecutiveErrors = 0;
  });
  es.addEventListener('error', () => {
    consecutiveErrors += 1;
    if (consecutiveErrors === 3) {
      captureEvent('sse_sync_disconnected', {
        ready_state: es.readyState,
        online: typeof navigator !== 'undefined' ? navigator.onLine : undefined,
        route: typeof window !== 'undefined' ? window.location.pathname : undefined,
      });
    }
  });
  es.addEventListener('sync', (e) => {
    consecutiveErrors = 0;
    try {
      const data = JSON.parse(e.data) as SyncEvent;
      onEvent(data);
    } catch (err) {
      console.error('Failed to parse SSE event data', err);
      captureException(err, { source: 'sse_parse' });
    }
  });
  return es;
}

export const getCustomerAliases = () => apiFetch<CustomerAliasesResponse>('/api/v1/customer-aliases');

export const setCustomerAlias = (alias: string, canonical: string, area?: string) =>
  apiFetch<{ status: string }>('/api/v1/customer-aliases', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ alias, canonical, area }),
  });

export const deleteCustomerAlias = (alias: string) =>
  apiFetch<{ status: string }>(`/api/v1/customer-aliases/${encodeURIComponent(alias)}`, {
    method: 'DELETE',
  });

export const setCustomerLocation = (
  customer: string,
  latitude: number | null,
  longitude: number | null,
  details?: {
    address?: string;
    recipient_name?: string;
    recipient_phone?: string;
  }
) =>
  apiFetch<{ status: string }>('/api/v1/customers/location', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      customer,
      latitude,
      longitude,
      ...(details?.address !== undefined ? { address: details.address } : {}),
      ...(details?.recipient_name !== undefined ? { recipient_name: details.recipient_name } : {}),
      ...(details?.recipient_phone !== undefined ? { recipient_phone: details.recipient_phone } : {}),
    }),
  });

export const getSenderInfo = () => apiFetch<SenderInfo>('/api/v1/sender-info');

export const setSenderInfo = (info: SenderInfo) =>
  apiFetch<SenderInfo>('/api/v1/sender-info', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(info),
  });
export interface AliasImportResult {
  status: string;
  imported: number;
  skipped: number;
  errors?: string[];
}

export const getCustomerAliasesExportUrl = () => `/api/v1/customer-aliases/export`;

export const importCustomerAliasesFile = (file: File, mode: 'merge' | 'replace' = 'merge') => {
  const fd = new FormData();
  fd.append('file', file);
  return apiFetch<AliasImportResult>(`/api/v1/customer-aliases/import?mode=${mode}`, {
    method: 'POST',
    body: fd,
  });
};


export const getUsers = () => apiFetch<UsersResponse>('/api/v1/admin/users');

export const getPermissions = () => apiFetch<{ permissions: Permission[] }>('/api/v1/admin/permissions');
export const getRoles = () => apiFetch<{ roles: Role[] }>('/api/v1/admin/roles');
export const saveRole = (id: number | undefined, input: RoleInput) =>
  apiFetch<{ role: Role }>(id === undefined ? '/api/v1/admin/roles' : `/api/v1/admin/roles/${id}`, {
    method: id === undefined ? 'POST' : 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(input),
  });
export const deleteRole = (id: number) => apiFetch<{ status: string }>(`/api/v1/admin/roles/${id}`, { method: 'DELETE' });

export const updateUserLocale = (locale: string) => apiFetch<{ locale: string }>('/api/v1/user/locale', {
  method: 'PUT',
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify({ locale }),
});

export const setUserRole = (email: string, roleId: number) =>
  apiFetch<{ status: string }>(`/api/v1/admin/users/${encodeURIComponent(email)}/role`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ role_id: roleId }),
  });

export const deleteUser = (email: string) =>
  apiFetch<{ status: string }>(`/api/v1/admin/users/${encodeURIComponent(email)}`, {
    method: 'DELETE',
  });

export const clearDatabase = () =>
  apiFetch<{ status: string; message: string }>('/api/v1/admin/clear-database', {
    method: 'POST',
  });

export const invalidateMapTileCache = () =>
  apiFetch<{ status: string; invalidated_at: string }>('/api/v1/admin/map-tiles/invalidate', {
    method: 'POST',
  });

export const getMapTileConfig = () =>
  apiFetch<MapTileConfigResponse>('/api/v1/map-tiles/config');

export const getWorkdayPolicies = () =>
  apiFetch<WorkdayPoliciesResponse>('/api/v1/workday-policies');

export const setWorkdayPolicy = (workDays: string[]) =>
  apiFetch<{ policy: WorkdayPoliciesResponse['policies'][number] }>('/api/v1/workday-policies', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ work_days: workDays }),
  });

// Accurate Online Integration Endpoints
export const getAccurateStatus = () =>
  apiFetch<AccurateStatus>('/api/v1/accurate/status');

export const accurateLogin = (payload: { challengeId?: string; otp?: string } = {}) =>
  apiFetch<{ status: string; challengeId?: string }>('/api/v1/accurate/login', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });

export const accurateLogout = () =>
  apiFetch<{ success: boolean }>('/api/v1/accurate/logout', {
    method: 'POST',
  });

export const getAccurateDatabases = () =>
  apiFetch<AccurateDatabase[]>('/api/v1/accurate/databases');

export const selectAccurateDatabase = (payload: { id?: number; uniqueId?: string }) =>
  apiFetch<{ success: boolean; database: AccurateDatabase }>('/api/v1/accurate/database', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });

export const searchAccurateItems = (params?: { q?: string; page?: number; pageSize?: number }) => {
  const query = qs(params);
  return apiFetch<AccurateSearchItemsResult>(`/api/v1/accurate/items${query ? '?' + query : ''}`);
};

export const getAccurateSources = () =>
  apiFetch<AccurateSourceInfo[]>('/api/v1/accurate/sources');

export const getAccurateSourceDocuments = (
  source: string,
  params?: { q?: string; from?: string; to?: string; page?: number; pageSize?: number }
) => {
  const query = qs(params);
  return apiFetch<AccurateDocumentsResult>(
    `/api/v1/accurate/sources/${encodeURIComponent(source)}/documents${query ? '?' + query : ''}`
  );
};

export const getAccurateSourceDocumentItems = (source: string, id: number | string) =>
  apiFetch<AccurateNormalizedItem[]>(
    `/api/v1/accurate/sources/${encodeURIComponent(source)}/documents/${encodeURIComponent(id)}/items`
  );

export const getPageDesigns = () =>
  apiFetch<PageDesignsResponse>('/api/v1/page-designs');

export const createPageDesign = (design: Omit<PageDesign, 'id' | 'created_at' | 'updated_at'>) =>
  apiFetch<{ status: string; id: number }>('/api/v1/page-designs', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(design),
  });

export const updatePageDesign = (id: number, design: Omit<PageDesign, 'id' | 'created_at' | 'updated_at'>) =>
  apiFetch<{ status: string }>(`/api/v1/page-designs/${id}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(design),
  });

export const deletePageDesign = (id: number) =>
  apiFetch<{ status: string }>(`/api/v1/page-designs/${id}`, {
    method: 'DELETE',
  });
export const getLabelLayoutPresets = () =>
  apiFetch<LabelLayoutPresetsResponse>('/api/v1/label-layout-presets');

export const createLabelLayoutPreset = (preset: Pick<LabelLayoutPreset, 'name' | 'label_layout'>) =>
  apiFetch<{ status: string; id: number }>('/api/v1/label-layout-presets', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(preset),
  });

export const updateLabelLayoutPreset = (id: number, preset: Pick<LabelLayoutPreset, 'name' | 'label_layout'>) =>
  apiFetch<{ status: string }>(`/api/v1/label-layout-presets/${id}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(preset),
  });

export const deleteLabelLayoutPreset = (id: number) =>
  apiFetch<{ status: string }>(`/api/v1/label-layout-presets/${id}`, { method: 'DELETE' });

export const getDeliveryCandidates = () =>
  apiFetch<DeliveryCandidatesResponse>('/api/v1/delivery-flow/candidates');

export const getDeliveryDrivers = () =>
  apiFetch<DeliveryDriversResponse>('/api/v1/delivery-drivers');

export const createDeliveryDriver = (driver: Omit<DeliveryDriver, 'id' | 'created_at' | 'updated_at'>) =>
  apiFetch<{ status: string; id: number; driver?: DeliveryDriver }>('/api/v1/delivery-drivers', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(driver),
  });

export const updateDeliveryDriver = (id: number, driver: Partial<DeliveryDriver>) =>
  apiFetch<{ status: string }>(`/api/v1/delivery-drivers/${id}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(driver),
  });

export const deleteDeliveryDriver = (id: number) =>
  apiFetch<{ status: string }>(`/api/v1/delivery-drivers/${id}`, {
    method: 'DELETE',
  });

export const getDeliveryRuns = (params?: {
  delivery_date?: string;
  status?: string;
  driver_name?: string;
  area?: string;
}) => {
  const query = qs(params);
  return apiFetch<DeliveryRunsResponse>(`/api/v1/delivery-runs${query ? '?' + query : ''}`);
};

export const getDeliveryRun = (id: number) =>
  apiFetch<{ run: DeliveryRun }>(`/api/v1/delivery-runs/${id}`);

export const createDeliveryRun = (run: DeliveryRun) =>
  apiFetch<{ status: string; id: number; run: DeliveryRun }>('/api/v1/delivery-runs', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(run),
  });

export const updateDeliveryRun = (id: number, run: DeliveryRun) =>
  apiFetch<{ status: string; run: DeliveryRun }>(`/api/v1/delivery-runs/${id}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(run),
  });

export const updateDeliveryRunStatus = (id: number, status: DeliveryRunStatus) =>
  apiFetch<{ status: string; run: DeliveryRun }>(`/api/v1/delivery-runs/${id}/status`, {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ status }),
  });

export const updateDeliveryRunDriver = (id: number, payload: { driver_id?: number; driver_name: string }) =>
  apiFetch<{ status: string; run: DeliveryRun }>(`/api/v1/delivery-runs/${id}/driver`, {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });

export const toggleDeliveryRunItemPick = (runId: number, itemId: number, picked: boolean) =>
  apiFetch<{ status: string; run: DeliveryRun }>(
    `/api/v1/delivery-runs/${runId}/items/${itemId}/pick`,
    {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ picked }),
    }
  );

export const deleteDeliveryRun = (id: number) =>
  apiFetch<{ status: string }>(`/api/v1/delivery-runs/${id}`, {
    method: 'DELETE',
  });

// Elitech Data Logger API
export const getDataloggerSessions = (params?: {
  from?: string;
  to?: string;
  q?: string;
  limit?: number;
  offset?: number;
}) => {
  const query = qs(params);
  return apiFetch<{ sessions: DataloggerSession[]; total: number }>(
    `/api/v1/datalogger/sessions${query ? '?' + query : ''}`,
  );
};

export const getDataloggerSession = (id: number) =>
  apiFetch<{ session: DataloggerSession }>(`/api/v1/datalogger/sessions/${id}`);

export const getDataloggerRecords = (sessionId: number) =>
  apiFetch<{ records: DataloggerRecord[] }>(`/api/v1/datalogger/sessions/${sessionId}/records`);

export const getDataloggerRecordsBatch = (sessionIds: number[]) =>
  apiFetch<{ records: Record<string, DataloggerRecord[]> }>('/api/v1/datalogger/records/batch', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ session_ids: sessionIds }),
  });

export const createDataloggerSession = (payload: {
  name: string;
  device_model: string;
  serial_number: string;
  records: Array<{ timestamp: string; temperature: number; humidity: number | null; flags: string }>;
}) =>
  apiFetch<{ session: DataloggerSession }>('/api/v1/datalogger/sessions', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });

export const deleteDataloggerSession = (id: number) =>
  apiFetch<{ status: string }>(`/api/v1/datalogger/sessions/${id}`, { method: 'DELETE' });

export const renameDataloggerSession = (id: number, name: string) =>
  apiFetch<{ status: string }>(`/api/v1/datalogger/sessions/${id}/name`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ name }),
  });

export const getDataloggerProfiles = () =>
  apiFetch<DataloggerProfilesResponse>('/api/v1/datalogger/profiles');

export const createDataloggerProfile = (payload: {
  name: string;
  config: DataloggerConfiguration;
}) =>
  apiFetch<{ status: string; id: number }>('/api/v1/datalogger/profiles', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });

export const updateDataloggerProfile = (
  id: number,
  payload: {
    name: string;
    config: DataloggerConfiguration;
  },
) =>
  apiFetch<{ status: string }>(`/api/v1/datalogger/profiles/${id}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });

export const deleteDataloggerProfile = (id: number) =>
  apiFetch<{ status: string }>(`/api/v1/datalogger/profiles/${id}`, {
    method: 'DELETE',
  });

export const getPurchaseOrders = (params?: {
  q?: string;
  supplier?: string;
  status?: string;
  type?: string;
  from?: string;
  to?: string;
  sort?: string;
  order?: string;
  limit?: number;
  offset?: number;
}) => {
  const query = qs(params);
  return apiFetch<PurchaseOrderListResponse>(`/api/v1/purchase-orders${query ? `?${query}` : ''}`);
};
