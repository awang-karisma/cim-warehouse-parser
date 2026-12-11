import { useSearchParams } from '@solidjs/router';
import { createResource, createSignal, onMount, Show, type Component } from 'solid-js';
import { disconnectSheetsConnection, getSheetsConnection, startSheetsConnection } from '~/api';
import { useAuth } from '~/auth';
import { Alert, AlertDescription } from '~/components/ui/alert';
import { AlertDialog, AlertDialogContent, AlertDialogDescription, AlertDialogTitle } from '~/components/ui/alert-dialog';
import { Button } from '~/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '~/components/ui/card';
import { Skeleton } from '~/components/ui/skeleton';
import { useI18n } from '~/i18n';

type Feedback = 'connected' | 'cancelled' | 'invalid_attempt' | 'sheet_unavailable' | 'authorization_failed' | 'disconnected';
const outcomes: readonly string[] = ['connected', 'cancelled', 'invalid_attempt', 'sheet_unavailable', 'authorization_failed'];

export const SheetsConnectionSettings: Component = () => {
  const auth = useAuth();
  const { t } = useI18n();
  const [params, setParams] = useSearchParams();
  const [status, { refetch }] = createResource(getSheetsConnection);
  const [feedback, setFeedback] = createSignal<Feedback>();
  const [busy, setBusy] = createSignal(false);
  const [failed, setFailed] = createSignal(false);
  const [confirming, setConfirming] = createSignal(false);
  onMount(() => {
    const value = params.sheets_connection;
    if (typeof value === 'string' && outcomes.includes(value)) setFeedback(value as Feedback);
    if (value !== undefined) setParams({ sheets_connection: undefined }, { replace: true });
  });
  const message = () => {
    switch (feedback()) {
      case 'connected': return status()?.state === 'connected' ? t('settings.sheetsConnection.saved') : '';
      case 'cancelled': return t('settings.sheetsConnection.cancelled');
      case 'invalid_attempt': return t('settings.sheetsConnection.invalidAttempt');
      case 'sheet_unavailable': return t('settings.sheetsConnection.sheetUnavailable');
      case 'authorization_failed': return t('settings.sheetsConnection.authorizationFailed');
      case 'disconnected': return t('settings.sheetsConnection.disconnected');
      default: return '';
    }
  };
  async function connect() {
    if (!auth.can('sync:trigger') || busy()) return;
    setBusy(true); setFailed(false);
    try { const result = await startSheetsConnection(); window.location.assign(result.authorization_url); }
    catch { setFailed(true); setBusy(false); }
  }
  async function disconnect() {
    if (busy()) return;
    setBusy(true); setFailed(false);
    try { await disconnectSheetsConnection(); setConfirming(false); await refetch(); setFeedback('disconnected'); }
    catch { setFailed(true); setConfirming(false); }
    finally { setBusy(false); }
  }
  return (
    <Show when={status.loading || status.error || status()?.state !== 'disabled'}>
      <Card>
        <CardHeader><CardTitle class="text-base font-semibold">{t('settings.sheetsConnection.title')}</CardTitle><CardDescription>{t('settings.sheetsConnection.description')}</CardDescription></CardHeader>
        <CardContent class="space-y-3">
          <Show when={!status.loading} fallback={<div aria-label={t('settings.sheetsConnection.loading')}><Skeleton class="h-5 w-40" /></div>}>
            <Show when={!status.error} fallback={<Alert variant="destructive"><AlertDescription>{t('settings.sheetsConnection.loadFailed')} <Button variant="outline" size="sm" onClick={() => void refetch()}>{t('settings.sheetsConnection.retry')}</Button></AlertDescription></Alert>}>
              <p class="text-sm text-muted-foreground">{status()?.state === 'connected' ? t('settings.sheetsConnection.connected') : status()?.state === 'reconnect_required' ? t('settings.sheetsConnection.reconnectRequired') : t('settings.sheetsConnection.notConnected')}</p>
              <div class="flex flex-wrap gap-2">
                <Button size="sm" disabled={busy() || !auth.can('sync:trigger')} onClick={() => void connect()}>{busy() ? t('settings.sheetsConnection.pending') : status()?.state === 'not_connected' ? t('settings.sheetsConnection.connect') : t('settings.sheetsConnection.reconnect')}</Button>
                <Show when={status()?.state === 'connected' || status()?.state === 'reconnect_required'}><Button size="sm" variant="outline" disabled={busy()} onClick={() => setConfirming(true)}>{t('settings.sheetsConnection.disconnect')}</Button></Show>
              </div>
              <Show when={!auth.can('sync:trigger')}><p class="text-sm text-muted-foreground">{t('settings.sheetsConnection.triggerRequired')}</p></Show>
              <Show when={message()}><p role="status" class="text-sm">{message()}</p></Show>
              <Show when={failed()}><p role="alert" class="text-sm text-destructive">{t('settings.sheetsConnection.actionFailed')}</p></Show>
            </Show>
          </Show>
        </CardContent>
        <AlertDialog open={confirming()} onOpenChange={setConfirming}><AlertDialogContent>
          <AlertDialogTitle>{t('settings.sheetsConnection.disconnect')}</AlertDialogTitle><AlertDialogDescription>{t('settings.sheetsConnection.confirm')}</AlertDialogDescription>
          <div class="mt-4 flex flex-wrap justify-end gap-2"><Button variant="outline" disabled={busy()} onClick={() => setConfirming(false)}>{t('common.cancel')}</Button><Button variant="destructive" disabled={busy()} onClick={() => void disconnect()}>{t('settings.sheetsConnection.disconnect')}</Button></div>
        </AlertDialogContent></AlertDialog>
      </Card>
    </Show>
  );
};
