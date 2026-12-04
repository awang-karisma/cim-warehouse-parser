import { SYNC_STATUS, WORKER_STATE } from '~/domain';
import { captureEvent, captureException } from '~/posthog';

import { type Component, createSignal, createResource, onCleanup, Show, For } from 'solid-js';
import { useI18n } from '~/i18n';
import { useAuth } from '~/auth';
import {
  IconBolt,
  IconLoader2,
  IconCircleCheck,
  IconCircleX,
  IconClock,
  IconSun,
  IconWorld,
  IconCalendar,
  IconRefresh,
  IconDatabase,
} from '@tabler/icons-solidjs';
import { getStatus, getSyncHistory, getConfig, getSystemInfo, triggerSync, subscribeSyncEvents } from '../api';
import { Card, CardHeader, CardTitle, CardDescription, CardContent } from '~/components/ui/card';
import {
  TableHeader,
  TableBody,
  TableHead,
  TableRow,
  TableCell,
} from '~/components/ui/table';
import { DataTable } from '~/components/DataTable';
import { Alert, AlertTitle, AlertDescription } from '~/components/ui/alert';
import { Button } from '~/components/ui/button';
import { Skeleton } from '~/components/ui/skeleton';
import { TableSkeleton } from '~/components/TableSkeleton';
import { Badge } from '../components/Badge';
import { Badge as UiBadge } from '~/components/ui/badge';

export const SyncManager: Component = () => {
  const { t } = useI18n();
  const auth = useAuth();
  const [status, { refetch: refetchStatus }] = createResource(() => auth.can('sync:read'), getStatus);
  const [history, { refetch: refetchHistory }] = createResource(() => auth.can('sync:read'), () => getSyncHistory({ limit: 10 }));
  const [config] = createResource(() => auth.can('system:read'), getConfig);
  const [system, { refetch: refetchSystem }] = createResource(() => auth.can('system:read'), getSystemInfo);
  const dbStatLabel = (key: string): string => {
    const labels: Record<string, string> = {
      database: t('settings.dbStatLabels.database'),
      schema: t('settings.dbStatLabels.schema'),
      database_size: t('settings.dbStatLabels.database_size'),
      active_connections: t('settings.dbStatLabels.active_connections'),
      cache_hit_ratio: t('settings.dbStatLabels.cache_hit_ratio'),
      pool_connections: t('settings.dbStatLabels.pool_connections'),
      journal_mode: t('settings.dbStatLabels.journal_mode'),
      page_size: t('settings.dbStatLabels.page_size'),
      page_count: t('settings.dbStatLabels.page_count'),
      freelist_count: t('settings.dbStatLabels.freelist_count'),
      foreign_keys: t('settings.dbStatLabels.foreign_keys'),
    };
    return labels[key] ?? key.replace(/_/g, ' ');
  };
  const dbStatEntries = () => Object.entries(system()?.database?.stats ?? {}).sort(([a], [b]) => a.localeCompare(b));

  // Live SSE sync state
  const [isSyncing, setIsSyncing] = createSignal(false);
  const [syncProgressMsg, setSyncProgressMsg] = createSignal<string>('');
  const [syncError, setSyncError] = createSignal<string>('');
  const canSync = () => auth.can('sync:trigger');
  let stream: EventSource | undefined;
  let mounted = true;
  onCleanup(() => { mounted = false; stream?.close(); });

  const handleManualSync = async () => {
    if (!canSync() || isSyncing()) return;

    setIsSyncing(true);
    setSyncProgressMsg(t('sync.connecting'));
    setSyncError('');

    try {
      if (auth.can('sync:read')) {
        stream = subscribeSyncEvents((event) => {
          if (mounted && auth.can('sync:read') && event.status === SYNC_STATUS.SYNCING) {
            setSyncProgressMsg(event.message || t('sync.synchronizingRemote'));
          }
        });
      }
      const result = await triggerSync();
      captureEvent('warehouse_sync_completed', {
        items_count: result.record?.items_count ?? 0,
        orders_count: result.record?.orders_count ?? 0,
        duration_ms: result.record?.duration_ms ?? 0,
      });
      if (mounted) setSyncProgressMsg(t('sync.syncSuccessDetail', { count: result.record?.items_count ?? 0, duration: result.record?.duration_ms ?? 0 }));
    } catch (err: unknown) {
      captureException(err, { source: 'warehouse_sync' });
      if (mounted) setSyncError(err instanceof Error ? err.message : t('sync.triggerSyncFailed'));
    } finally {
      stream?.close();
      stream = undefined;
      if (mounted) {
        setIsSyncing(false);
        if (auth.can('sync:read')) {
          void refetchStatus();
          void refetchHistory();
          if (auth.can('system:read')) void refetchSystem();
        }
      }
    }
  };

  const formatDateTime = (dateStr?: string) => {
    if (!dateStr) return '-';
    const d = new Date(dateStr);
    return isNaN(d.getTime()) ? dateStr : d.toLocaleString();
  };

  return (
    <div class="flex flex-1 flex-col gap-6">
      {/* Live Worker State Hero Card */}
      <Card>
        <CardHeader class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-4 space-y-0">
          <div>
            <div class="flex items-center gap-2">
              <CardTitle class="text-base font-semibold">{t('syncManager.liveState')}</CardTitle>
              <Badge
				status={isSyncing() ? SYNC_STATUS.SYNCING : status()?.status || WORKER_STATE.IDLE}
                kind="sync"
                pill
              />
            </div>
            <CardDescription class="mt-1">
              {t('syncManager.liveStateDesc')}
            </CardDescription>
          </div>
          <Show when={canSync()}>
            <Button
              size="sm"
              disabled={isSyncing()}
              onClick={handleManualSync}
              class="gap-2 self-start sm:self-auto"
            >
              <Show
                when={isSyncing()}
                fallback={
                  <>
                    <IconBolt class="size-4" />
                    <span>{t('sync.syncNow')}</span>
                  </>
                }
              >
                <IconLoader2 class="size-4 animate-spin" />
                <span>{t('sync.syncing')}</span>
              </Show>
            </Button>
          </Show>
        </CardHeader>
        <CardContent class="space-y-4">
          <Show when={isSyncing() || syncProgressMsg() || syncError()}>
            <Alert variant={syncError() ? 'destructive' : 'default'} class="border">
              <Show
                when={isSyncing()}
                fallback={
                  syncError() ? (
                    <IconCircleX class="size-4 text-destructive" />
                  ) : (
                    <IconCircleCheck class="size-4 text-status-selesai" />
                  )
                }
              >
                <IconLoader2 class="size-4 animate-spin text-primary" />
              </Show>
              <AlertTitle>
                {isSyncing() ? t('sync.operationActive') : syncError() ? t('sync.syncFailed') : t('sync.syncComplete')}
              </AlertTitle>
              <AlertDescription>{syncError() || syncProgressMsg()}</AlertDescription>
            </Alert>
          </Show>

          <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
            <div class="rounded-lg border bg-muted/30 p-3.5 space-y-1">
              <div class="text-xs font-medium text-muted-foreground">{t('syncManager.lastSyncCompleted')}</div>
              <div class="text-sm font-semibold text-foreground">
                {status.loading ? <Skeleton class="h-5 w-24" /> : formatDateTime(status()?.last_sync)}
              </div>
            </div>
            <div class="rounded-lg border bg-muted/30 p-3.5 space-y-1">
              <div class="text-xs font-medium text-muted-foreground">{t('syncManager.nextScheduledSync')}</div>
              <div class="text-sm font-semibold text-foreground">
                {status.loading ? <Skeleton class="h-5 w-24" /> : formatDateTime(status()?.next_sync)}
              </div>
            </div>
            <div class="rounded-lg border bg-muted/30 p-3.5 space-y-1">
              <div class="text-xs font-medium text-muted-foreground">{t('syncManager.lastSyncDuration')}</div>
              <div class="text-sm font-semibold font-mono text-foreground">
                {status.loading ? (
                  <Skeleton class="h-5 w-16" />
                ) : status()?.last_duration_ms ? (
                  `${status()!.last_duration_ms} ms`
                ) : (
                  '< 1s'
                )}
              </div>
            </div>
            <div class="rounded-lg border bg-muted/30 p-3.5 space-y-1">
              <div class="text-xs font-medium text-muted-foreground">{t('settings.workingHours')}</div>
              <div class="text-sm font-semibold text-foreground flex items-center gap-2">
                <span
                  class={`size-2 rounded-full inline-block ${
                    status()?.is_inside_work_hours ? 'bg-status-selesai' : 'bg-status-proses'
                  }`}
                />
                <span>
                  {status()?.is_inside_work_hours ? t('syncManager.insideWindow') : t('syncManager.outsideWindow')}
                </span>
              </div>
            </div>
          </div>
        </CardContent>
      </Card>

      {/* Worker Configuration Card */}
      <Show when={auth.can('system:read')}>
      <Card>
        <CardHeader>
          <CardTitle class="text-base font-semibold">{t('syncManager.workerConfig')}</CardTitle>
          <CardDescription>{t('syncManager.workerConfigDesc')}</CardDescription>
        </CardHeader>
        <CardContent>
          <div class="grid gap-3 sm:grid-cols-2">
            <div class="rounded-lg border bg-muted/20 p-3.5 space-y-1">
              <div class="text-xs text-muted-foreground font-medium flex items-center gap-1.5">
                <IconClock class="size-4 text-primary" />
                <span>{t('settings.syncInterval')}</span>
              </div>
              <div class="text-sm font-semibold">{config()?.sync_interval || '15m'}</div>
            </div>

            <div class="rounded-lg border bg-muted/20 p-3.5 space-y-1">
              <div class="text-xs text-muted-foreground font-medium flex items-center gap-1.5">
                <IconSun class="size-4 text-primary" />
                <span>{t('syncManager.dailyWorkHours')}</span>
              </div>
              <div class="text-sm font-semibold">
                {config()?.work_hours_start || '08:00'} – {config()?.work_hours_end || '17:00'}
              </div>
            </div>

            <div class="rounded-lg border bg-muted/20 p-3.5 space-y-1">
              <div class="text-xs text-muted-foreground font-medium flex items-center gap-1.5">
                <IconWorld class="size-4 text-primary" />
                <span>{t('settings.timezone')}</span>
              </div>
              <div class="text-sm font-semibold">{config()?.timezone || 'Asia/Makassar'}</div>
            </div>

            <div class="rounded-lg border bg-muted/20 p-3.5 space-y-1">
              <div class="text-xs text-muted-foreground font-medium flex items-center gap-1.5">
                <IconCalendar class="size-4 text-primary" />
                <span>{t('settings.activeWorkDays')}</span>
              </div>
              <div class="text-sm font-semibold">
                {config()?.work_days ? config()!.work_days.join(', ') : t('syncManager.defaultWorkDays')}
              </div>
            </div>

            <div class="rounded-lg border bg-muted/20 p-3.5 space-y-1 sm:col-span-2">
              <div class="text-xs text-muted-foreground font-medium">{t('syncManager.remoteSpreadsheetId')}</div>
              <div class="text-xs font-mono font-semibold text-foreground break-all">
                {config()?.spreadsheet_id || '-'}
              </div>
            </div>
          </div>
        </CardContent>
      </Card>
      </Show>

      {/* Active Database Status Card */}
      <Show when={auth.can('system:read')}>
      <Card>
        <CardHeader class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3 space-y-0">
          <div class="flex items-center gap-2">
            <IconDatabase class="size-5 text-primary" />
            <div>
              <CardTitle class="text-base font-semibold">{t('settings.dbDiagnosticsTitle')}</CardTitle>
              <CardDescription>{t('settings.dbDiagnosticsDesc')}</CardDescription>
            </div>
          </div>
          <Show when={system()?.database}>
            {(db) => (
              <div class="flex items-center gap-2">
                <UiBadge variant="outline" class="font-mono text-xs uppercase">{db().driver}</UiBadge>
                <UiBadge variant={db().connected ? 'success' : 'error'} class="text-xs">
                  {db().connected ? t('settings.dbConnected') : t('settings.dbDisconnected')}
                </UiBadge>
              </div>
            )}
          </Show>
        </CardHeader>
        <CardContent class="space-y-4">
          <Show when={!system.loading} fallback={<Skeleton class="h-24 w-full" />}>
            <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
              <div class="rounded-lg border bg-muted/20 p-3.5 space-y-1">
                <div class="text-xs text-muted-foreground font-medium">{t('settings.dbEngine')}</div>
                <div class="text-sm font-semibold">{system()?.database?.engine || system()?.db_driver || '-'}</div>
              </div>
              <div class="rounded-lg border bg-muted/20 p-3.5 space-y-1">
                <div class="text-xs text-muted-foreground font-medium">{t('settings.dbSchemaVersion')}</div>
                <div class="text-sm font-mono font-semibold">
                  {system()?.database ? `v${system()!.database!.schema_version} / v${system()!.database!.required_version}` : '-'}
                </div>
              </div>
              <div class="rounded-lg border bg-muted/20 p-3.5 space-y-1">
                <div class="text-xs text-muted-foreground font-medium">{t('settings.dbPath')}</div>
                <div class="text-xs font-mono font-semibold text-foreground break-all">
                  {system()?.database?.location || system()?.db_path || '-'}
                </div>
              </div>
            </div>

            <Show when={dbStatEntries().length > 0}>
              <div class="grid gap-2.5 sm:grid-cols-2 lg:grid-cols-4">
                <For each={dbStatEntries()}>
                  {([key, value]) => (
                    <div class="rounded-lg border bg-muted/15 p-3 space-y-1">
                      <div class="text-[11px] text-muted-foreground">{dbStatLabel(key)}</div>
                      <div class="text-xs font-mono font-semibold text-foreground break-all">{value}</div>
                    </div>
                  )}
                </For>
              </div>
            </Show>

            <Show when={system()?.tables}>
              {(tables) => (
                <div class="grid gap-2.5 sm:grid-cols-3">
                  <For each={Object.entries(tables())}>
                    {([tbl, stat]) => (
                      <div class="rounded-lg border bg-muted/10 px-3.5 py-2.5 flex items-center justify-between">
                        <span class="font-mono text-xs text-muted-foreground">{tbl}</span>
                        <span class="text-xs font-semibold tabular-nums">
                          {stat.row_count.toLocaleString()} {t('settings.rowsUnit')}
                        </span>
                      </div>
                    )}
                  </For>
                </div>
              )}
            </Show>
          </Show>
        </CardContent>
      </Card>
      </Show>

      {/* Sync History Table Card */}
      <Card>
        <CardHeader class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-4 space-y-0">
          <div>
            <CardTitle class="text-base font-semibold">{t('syncManager.syncHistory')}</CardTitle>
            <CardDescription>{t('syncManager.syncHistoryDesc')}</CardDescription>
          </div>
          <Button
            variant="outline"
            size="sm"
            onClick={() => auth.can('sync:read') && void refetchHistory()}
            class="gap-1.5 text-xs h-8 self-start sm:self-auto"
          >
            <IconRefresh class="size-3.5" />
            <span>{t('common.refresh')}</span>
          </Button>
        </CardHeader>
        <CardContent>
          <DataTable>
              <TableHeader>
                <TableRow>
                  <TableHead class="w-16">{t('syncManager.id')}</TableHead>
                  <TableHead>{t('syncManager.syncTimestamp')}</TableHead>
                  <TableHead>{t('syncManager.status')}</TableHead>
                  <TableHead class="text-right">{t('syncManager.items')}</TableHead>
                  <TableHead class="text-right">{t('syncManager.orders')}</TableHead>
                  <TableHead class="text-right">{t('syncManager.duration')}</TableHead>
                  <TableHead>{t('syncManager.errorMessage')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                <Show
                  when={!history.loading}
                  fallback={
                    <TableSkeleton columns={7} rows={3} />
                  }
                >
                  <Show
                    when={history()?.records && history()!.records.length > 0}
                    fallback={
                      <TableRow>
                        <TableCell colspan={7} class="h-20 text-center text-muted-foreground">
                          {t('syncManager.noSyncRecords')}
                        </TableCell>
                      </TableRow>
                    }
                  >
                    <For each={history()?.records}>
                      {(rec) => (
                        <TableRow>
                          <TableCell class="font-mono text-xs text-muted-foreground">
                            #{rec.id}
                          </TableCell>
                          <TableCell class="text-xs text-foreground">
                            {formatDateTime(rec.synced_at)}
                          </TableCell>
                          <TableCell>
                            <Badge status={rec.status} kind="sync" />
                          </TableCell>
                          <TableCell class="text-right font-medium text-xs">
                            {rec.items_count} {t('common.itemsCount')}
                          </TableCell>
                          <TableCell class="text-right text-xs">
                            {rec.orders_count} {t('common.ordersCount')}
                          </TableCell>
                          <TableCell class="text-right font-mono text-xs text-muted-foreground">
                            {rec.duration_ms > 0 ? `${rec.duration_ms} ms` : '<1s'}
                          </TableCell>
                          <TableCell class="text-xs text-destructive max-w-[220px] truncate">
                            {rec.error_message || '-'}
                          </TableCell>
                        </TableRow>
                      )}
                    </For>
                  </Show>
                </Show>
              </TableBody>
          </DataTable>
        </CardContent>
      </Card>
    </div>
  );
};
