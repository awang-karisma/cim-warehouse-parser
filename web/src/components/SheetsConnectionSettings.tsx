import { IconAlertTriangle, IconCircleCheck, IconExternalLink, IconLoader2 } from '@tabler/icons-solidjs';
import { createEffect, createResource, createSignal, For, on, onCleanup, onMount, Show, type Component } from 'solid-js';
import {
  checkSheetsSpreadsheet, completeSheetsConnection, disconnectSheetsConnection, getSheetsConnection, getSheetsPickerSession, getSheetsTabs, saveSheetsSpreadsheet, saveSheetsTabs,
  startSheetsConnection, type SheetsAttempt, type SheetsConnectResult, type SpreadsheetVerdict, type SpreadsheetVerification,
} from '~/api';
import { useAuth } from '~/auth';
import { Alert, AlertDescription } from '~/components/ui/alert';
import { AlertDialog, AlertDialogContent, AlertDialogDescription, AlertDialogTitle } from '~/components/ui/alert-dialog';
import { Badge } from '~/components/ui/badge';
import { Button } from '~/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '~/components/ui/card';
import { Skeleton } from '~/components/ui/skeleton';
import { TextField, TextFieldDescription, TextFieldInput, TextFieldLabel } from '~/components/ui/text-field';
import { useI18n } from '~/i18n';
import { DRIVE_FILE_SCOPE, loadGoogleOAuth, requestGoogleCode, SHEETS_SCOPE, type PopupOutcome } from '~/lib/googleOAuth';
import { pickDriveFile } from '~/lib/googlePicker';
import { createDebouncedSignal } from '~/utils/debounce';
import { parseSpreadsheetRef, spreadsheetUrl } from '~/utils/spreadsheetRef';

type Feedback = SheetsConnectResult | 'disconnected' | 'spreadsheet_saved' | 'tabs_saved' | 'popup_blocked';
const CHECK_DELAY_MS = 700;
// Attempts last 10 minutes on the server; refresh well before that so a click never waits on the network.
const ATTEMPT_REFRESH_MS = 8 * 60 * 1000;

export const SheetsConnectionSettings: Component = () => {
  const auth = useAuth();
  const { t, locale } = useI18n();
  const [status, { refetch }] = createResource(getSheetsConnection);
  const [feedback, setFeedback] = createSignal<Feedback>();
  const [busy, setBusy] = createSignal(false);
  const [failed, setFailed] = createSignal(false);
  const [confirming, setConfirming] = createSignal(false);
  const [input, debouncedInput, setInput, flushInput] = createDebouncedSignal('', CHECK_DELAY_MS);
  const [touched, setTouched] = createSignal(false);
  const [verification, setVerification] = createSignal<SpreadsheetVerification>();
  const [checking, setChecking] = createSignal<string>();
  const [saveVerdict, setSaveVerdict] = createSignal<SpreadsheetVerdict>();
  const [excelPending, setExcelPending] = createSignal(false);
  const [autoPick, setAutoPick] = createSignal(false);
  const [attempt, setAttempt] = createSignal<SheetsAttempt>();
  const [googleReady, setGoogleReady] = createSignal(false);

  // Google's popup must open inside the click, so the library and the one-use attempt are prepared ahead.
  let refreshTimer: number | undefined;
  async function prepare() {
    window.clearTimeout(refreshTimer);
    if (!auth.can('sync:trigger') || status()?.state === 'disabled') return;
    try { setAttempt(await startSheetsConnection()); }
    catch { setAttempt(undefined); }
    refreshTimer = window.setTimeout(() => void prepare(), ATTEMPT_REFRESH_MS);
  }
  onMount(() => { loadGoogleOAuth().then(() => setGoogleReady(true), () => setGoogleReady(false)); });
  createEffect(on(() => status()?.state, (state) => { if (state && state !== 'disabled' && !attempt()) void prepare(); }));
  onCleanup(() => window.clearTimeout(refreshTimer));

  const savedId = () => status()?.spreadsheet_id ?? '';
  const connected = () => status()?.state === 'connected';
  const canTrigger = () => auth.can('sync:trigger');
  const [tabs, { refetch: refetchTabs }] = createResource(() => connected() ? 'connected' : undefined, () => getSheetsTabs());
  const [primarySheet, setPrimarySheet] = createSignal('');
  const [purchaseOrderSheet, setPurchaseOrderSheet] = createSignal('');
  const [tabsTouched, setTabsTouched] = createSignal(false);
  const [tabsBusy, setTabsBusy] = createSignal(false);
  const [tabsFailed, setTabsFailed] = createSignal(false);
  const tabsChanged = () => {
    const catalog = tabs();
    return Boolean(catalog) && (primarySheet() !== catalog!.primary_sheet || purchaseOrderSheet() !== catalog!.purchase_order_sheet);
  };
  createEffect(on(() => tabs(), (catalog) => {
    if (catalog && !tabsTouched()) {
      setPrimarySheet(catalog.primary_sheet);
      setPurchaseOrderSheet(catalog.purchase_order_sheet);
    }
  }));
  // Seed the field with the saved spreadsheet until the operator edits it.
  createEffect(() => { const id = savedId(); if (!touched()) flushInput(id); });

  const parsedId = () => parseSpreadsheetRef(input());
  const invalidInput = () => touched() && input().trim() !== '' && parsedId() === null;
  const changed = () => parsedId() !== null && parsedId() !== savedId();
  const currentVerification = () => { const v = verification(); return v && v.spreadsheet_id === parsedId() ? v : undefined; };
  const verified = () => currentVerification()?.result === 'ok';

  // Auto-check once the debounced input is a locally valid, changed spreadsheet ID.
  let controller: AbortController | undefined;
  let sequence = 0;
  onCleanup(() => controller?.abort());
  function runCheck(id: string) {
    controller?.abort();
    const mine = ++sequence;
    const ctl = new AbortController();
    controller = ctl;
    setChecking(id);
    checkSheetsSpreadsheet(id, ctl.signal)
      .then((v) => { if (mine === sequence) setVerification(v); })
      .catch(() => { if (mine === sequence && !ctl.signal.aborted) setVerification({ spreadsheet_id: id, result: 'unavailable' }); })
      .finally(() => { if (mine === sequence) setChecking(undefined); });
  }
  createEffect(on([() => parseSpreadsheetRef(debouncedInput()), connected, savedId], ([id, isConnected, saved]) => {
    controller?.abort();
    controller = undefined;
    setChecking(undefined);
    if (!id || !isConnected || id === saved) return;
    runCheck(id);
  }));
  // After Drive file access was granted, open the picker for the restored Excel file once.
  createEffect(() => {
    if (autoPick() && currentVerification()?.result === 'excel_requires_pick') { setAutoPick(false); void pickFile(); }
  });

  const message = () => {
    switch (feedback()) {
      case 'connected': return connected() ? t('settings.sheetsConnection.saved') : '';
      case 'popup_blocked': return t('settings.sheetsConnection.popupBlocked');
      case 'reauthorization_required': return t('settings.sheetsConnection.reauthorizationRequired');
      case 'cancelled': return t('settings.sheetsConnection.cancelled');
      case 'invalid_attempt': return t('settings.sheetsConnection.invalidAttempt');
      case 'sheet_unavailable': return t('settings.sheetsConnection.sheetUnavailable');
      case 'authorization_failed': return t('settings.sheetsConnection.authorizationFailed');
      case 'disconnected': return t('settings.sheetsConnection.disconnected');
      case 'tabs_saved': return t('settings.sheetsConnection.tabs.saved');
      case 'excel_file': return t('settings.sheetsConnection.excel.connectFirst');
      case 'file_access_granted': return t('settings.sheetsConnection.excel.accessGranted');
      case 'file_access_denied': return t('settings.sheetsConnection.excel.accessDenied');
      default: return '';
    }
  };
  const verdictMessage = (verdict: SpreadsheetVerdict) => {
    switch (verdict) {
      case 'not_found': return t('settings.sheetsConnection.spreadsheet.notFound');
      case 'access_denied': return t('settings.sheetsConnection.spreadsheet.accessDenied');
      case 'unsupported_format': return t('settings.sheetsConnection.spreadsheet.unsupportedFormat');
      case 'excel_requires_access': return t('settings.sheetsConnection.excel.needsAccess');
      case 'excel_requires_pick': return t('settings.sheetsConnection.excel.needsPick');
      case 'missing_tab': return t('settings.sheetsConnection.spreadsheet.missingTab');
      case 'empty_header': return t('settings.sheetsConnection.spreadsheet.emptyHeader');
      case 'not_connected': return t('settings.sheetsConnection.spreadsheet.notConnected');
      case 'reconnect_required': return t('settings.sheetsConnection.spreadsheet.reconnectRequired');
      default: return t('settings.sheetsConnection.spreadsheet.unavailable');
    }
  };

  const canAuthorize = () => canTrigger() && !busy() && googleReady() && Boolean(attempt()) && Boolean(parsedId());
  // Opens Google's consent popup synchronously from the click. fileAccess requests drive.file only
  // (incremental); otherwise a changed spreadsheet travels with the consent and is saved only if it verifies.
  function authorize(fileAccess: boolean) {
    const prepared = attempt();
    if (!canTrigger() || busy() || !parsedId() || invalidInput()) return;
    if (!prepared || !googleReady() || Date.parse(prepared.expires_at) - Date.now() < 30_000) { setFailed(true); void prepare(); return; }
    const spreadsheet = !fileAccess && changed() ? parsedId()! : undefined;
    setBusy(true); setFailed(false); setFeedback(undefined); setAttempt(undefined);
    try {
      requestGoogleCode({
        clientId: prepared.client_id, state: prepared.state, selectAccount: !fileAccess,
        scopes: fileAccess ? [SHEETS_SCOPE, DRIVE_FILE_SCOPE] : [SHEETS_SCOPE],
        onOutcome: (outcome) => void finish(prepared.state, outcome, spreadsheet, fileAccess),
      });
    } catch { setBusy(false); setFailed(true); void prepare(); }
  }
  async function finish(state: string, outcome: PopupOutcome, spreadsheet: string | undefined, fileAccess: boolean) {
    try {
      if ('error' in outcome) {
        setFeedback(outcome.error === 'access_denied' ? 'cancelled' : outcome.error === 'popup_failed_to_open' ? 'popup_blocked' : 'authorization_failed');
        return;
      }
      const { result } = await completeSheetsConnection({ state, code: outcome.code, spreadsheet, file_access: fileAccess || undefined });
      setFeedback(result);
      if (result === 'excel_file') setExcelPending(true);
      if (result === 'connected') { setTabsTouched(false); if (spreadsheet) setTouched(false); }
      await refetch();
      await refetchTabs();
      if (result === 'file_access_granted') {
        setExcelPending(false);
        const id = parsedId();
        if (id) { setAutoPick(true); runCheck(id); }
      }
    } catch { setFailed(true); }
    finally { setBusy(false); void prepare(); }
  }
  async function pickFile() {
    const id = parsedId();
    if (!id || !canTrigger() || busy()) return;
    setBusy(true); setFailed(false);
    try {
      const session = await getSheetsPickerSession();
      const picked = await pickDriveFile({
        fileId: id, accessToken: session.access_token, appId: session.app_id, developerKey: session.developer_key,
        locale: locale(), title: t('settings.sheetsConnection.excel.pickerTitle'),
      });
      if (picked) {
        if (picked !== id) { setTouched(true); flushInput(picked); }
        runCheck(picked);
      }
    } catch { setFailed(true); }
    finally { setBusy(false); }
  }
  const showGrantAccess = () => !invalidInput() && changed() && (currentVerification()?.result === 'excel_requires_access' || (excelPending() && !connected()));
  async function save() {
    const id = parsedId();
    if (!id || !verified() || !canTrigger() || busy()) return;
    setBusy(true); setFailed(false); setSaveVerdict(undefined); setFeedback(undefined);
    try {
      const result = await saveSheetsSpreadsheet(id);
      if (result.result === 'ok') {
        await refetch();
        await refetchTabs();
        setTabsTouched(false);
        setTouched(false);
        flushInput(id);
        setFeedback('spreadsheet_saved');
      } else {
        setVerification(result);
        setSaveVerdict(result.result);
      }
    } catch { setFailed(true); }
    finally { setBusy(false); }
  }

  async function saveTabs() {
    if (!connected() || !primarySheet() || !canTrigger() || busy() || tabsBusy()) return;
    setTabsBusy(true); setBusy(true); setTabsFailed(false); setFeedback(undefined);
    try {
      const result = await saveSheetsTabs({ primary_sheet: primarySheet(), purchase_order_sheet: purchaseOrderSheet() });
      if (result.result === 'ok') {
        setTabsTouched(false);
        await refetchTabs();
        setFeedback('tabs_saved');
      } else {
        setTabsFailed(true);
      }
    } catch { setTabsFailed(true); }
    finally { setTabsBusy(false); setBusy(false); }
  }
  function revert() {
    setTouched(false);
    flushInput(savedId());
    setSaveVerdict(undefined);
  }
  async function disconnect() {
    if (busy()) return;
    setBusy(true); setFailed(false);
    try { await disconnectSheetsConnection(); setConfirming(false); await refetch(); setFeedback('disconnected'); }
    catch { setFailed(true); setConfirming(false); }
    finally { setBusy(false); void prepare(); }
  }

  const SpreadsheetCheck: Component = () => (
    <div class="min-h-5 text-sm" aria-live="polite">
      <Show when={invalidInput()}>
        <p class="flex items-center gap-1.5 text-destructive"><IconAlertTriangle class="size-4 shrink-0" />{t('settings.sheetsConnection.spreadsheet.invalid')}</p>
      </Show>
      <Show when={!invalidInput() && changed()}>
        <Show when={connected()} fallback={<p class="text-muted-foreground">{t('settings.sheetsConnection.spreadsheet.verifyOnConnect')}</p>}>
          <Show when={checking() === parsedId() || (input() !== debouncedInput() && !currentVerification())}
            fallback={
              <Show when={currentVerification()}>
                {(v) => (
                  <Show when={v().result === 'ok'} fallback={<p class="flex items-start gap-1.5 text-destructive"><IconAlertTriangle class="mt-0.5 size-4 shrink-0" /><span>{verdictMessage(v().result)}</span></p>}>
                    <p class="flex items-center gap-1.5 text-success-foreground"><IconCircleCheck class="size-4 shrink-0" /><span class="min-w-0 truncate">{v().title ? t('settings.sheetsConnection.spreadsheet.verifiedTitle', { title: v().title! }) : t('settings.sheetsConnection.spreadsheet.verified')}</span></p>
                  </Show>
                )}
              </Show>
            }>
            <p class="flex items-center gap-1.5 text-muted-foreground"><IconLoader2 class="size-4 shrink-0 animate-spin" />{t('settings.sheetsConnection.spreadsheet.checking')}</p>
          </Show>
        </Show>
      </Show>
    </div>
  );

  const SheetTabs: Component = () => (
    <Show when={connected()}>
      <div class="space-y-3 rounded-md border p-3" aria-live="polite">
        <div>
          <p class="text-sm font-semibold">{t('settings.sheetsConnection.tabs.title')}</p>
          <p class="text-xs text-muted-foreground">{t('settings.sheetsConnection.tabs.help')}</p>
        </div>
        <Show when={!tabs.loading} fallback={<p class="flex items-center gap-1.5 text-sm text-muted-foreground"><IconLoader2 class="size-4 animate-spin" />{t('settings.sheetsConnection.tabs.checking')}</p>}>
          <Show when={!tabs.error} fallback={<p class="flex flex-wrap items-center gap-2 text-sm text-destructive">{t('settings.sheetsConnection.tabs.loadFailed')} <Button size="sm" variant="outline" onClick={() => void refetchTabs()}>{t('settings.sheetsConnection.retry')}</Button></p>}>
            <Show when={tabs()?.result === 'ok'} fallback={<p class="text-sm text-destructive">{verdictMessage(tabs()?.result ?? 'unavailable')}</p>}>
              <div class="grid gap-3 sm:grid-cols-2">
                <label class="grid gap-1.5 text-xs font-semibold">
                  <span>{t('settings.sheetsConnection.tabs.primaryLabel')}</span>
                  <select class="h-9 w-full rounded-md border border-input bg-background px-2 text-sm font-normal" value={primarySheet()} disabled={tabsBusy() || busy()} onChange={(event) => { setTabsTouched(true); setPrimarySheet(event.currentTarget.value); }}>
                    <option value="">{t('settings.sheetsConnection.tabs.choose')}</option>
                    <For each={tabs()?.sheets ?? []}>{(sheet) => <option value={sheet}>{sheet}</option>}</For>
                  </select>
                </label>
                <label class="grid gap-1.5 text-xs font-semibold">
                  <span>{t('settings.sheetsConnection.tabs.purchaseOrderLabel')}</span>
                  <select class="h-9 w-full rounded-md border border-input bg-background px-2 text-sm font-normal" value={purchaseOrderSheet()} disabled={tabsBusy() || busy()} onChange={(event) => { setTabsTouched(true); setPurchaseOrderSheet(event.currentTarget.value); }}>
                    <option value="">{t('settings.sheetsConnection.tabs.none')}</option>
                    <For each={tabs()?.sheets ?? []}>{(sheet) => <option value={sheet}>{sheet}</option>}</For>
                  </select>
                </label>
              </div>
              <p class="text-xs text-muted-foreground">{t('settings.sheetsConnection.tabs.noReauth')}</p>
              <div class="flex flex-wrap items-center gap-2">
                <Button size="sm" disabled={!tabsChanged() || !primarySheet() || !canTrigger() || tabsBusy() || busy()} onClick={() => void saveTabs()}>{tabsBusy() ? <><IconLoader2 class="size-3.5 animate-spin" />{t('settings.sheetsConnection.pending')}</> : t('settings.sheetsConnection.tabs.save')}</Button>
                <Show when={!canTrigger()}><span class="text-xs text-muted-foreground">{t('settings.sheetsConnection.triggerRequired')}</span></Show>
              </div>
              <Show when={tabsFailed()}><p role="alert" class="text-sm text-destructive">{t('settings.sheetsConnection.tabs.saveFailed')}</p></Show>
            </Show>
          </Show>
        </Show>
      </div>
    </Show>
  );

  // The server has no OAuth client configured: say so, name what to set, and where sync reads from meanwhile.
  const DisabledNotice = () => (
    <Alert>
      <IconAlertTriangle class="size-4" />
      <AlertDescription class="space-y-2">
        <p class="font-medium text-foreground">{t('settings.sheetsConnection.disabled.title')}</p>
        <p>{t('settings.sheetsConnection.disabled.explain')}</p>
        <Show when={status()?.missing?.length}>
          <ul class="flex flex-wrap gap-1.5">
            <For each={status()?.missing}>{(name) => <li><code class="rounded bg-muted px-1.5 py-0.5 font-mono text-xs text-foreground">{name}</code></li>}</For>
          </ul>
        </Show>
        <p>{t(`settings.sheetsConnection.disabled.fallback.${status()?.fallback ?? 'csv'}`)}</p>
        <p class="text-xs">{t('settings.sheetsConnection.disabled.restart')}</p>
      </AlertDescription>
    </Alert>
  );

  return (
    <Card>
        <CardHeader><CardTitle class="text-base font-semibold">{t('settings.sheetsConnection.title')}</CardTitle><CardDescription>{t('settings.sheetsConnection.description')}</CardDescription></CardHeader>
        <CardContent class="space-y-4">
          <Show when={!status.loading} fallback={<div aria-label={t('settings.sheetsConnection.loading')}><Skeleton class="h-5 w-40" /></div>}>
            <Show when={!status.error} fallback={<Alert variant="destructive"><AlertDescription>{t('settings.sheetsConnection.loadFailed')} <Button variant="outline" size="sm" onClick={() => void refetch()}>{t('settings.sheetsConnection.retry')}</Button></AlertDescription></Alert>}>
            <Show when={status()?.state !== 'disabled'} fallback={<DisabledNotice />}>
              <p class="text-sm text-muted-foreground">{connected() ? t('settings.sheetsConnection.connected') : status()?.state === 'reconnect_required' ? t('settings.sheetsConnection.reconnectRequired') : t('settings.sheetsConnection.notConnected')}</p>

              <div class="space-y-2">
                <TextField value={input()} onChange={(value) => { setTouched(true); setSaveVerdict(undefined); setInput(value); }} disabled={busy()} class="w-full">
                  <TextFieldLabel class="text-xs font-semibold">{t('settings.sheetsConnection.spreadsheet.label')}</TextFieldLabel>
                  <TextFieldInput
                    type="text" spellcheck={false} autocomplete="off" inputMode="url"
                    placeholder={t('settings.sheetsConnection.spreadsheet.placeholder')}
                    aria-invalid={invalidInput() || undefined}
                    onKeyDown={(e: KeyboardEvent) => {
                      if (e.key !== 'Enter') return;
                      e.preventDefault();
                      flushInput();
                      if (verified() && changed() && connected()) void save();
                    }}
                    onBlur={() => flushInput()}
                  />
                  <TextFieldDescription class="text-xs">{t('settings.sheetsConnection.spreadsheet.help')}</TextFieldDescription>
                </TextField>
                <div class="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
                  <span>{t('settings.sheetsConnection.spreadsheet.current')}</span>
                  <a href={spreadsheetUrl(savedId())} target="_blank" rel="noopener noreferrer" class="inline-flex min-w-0 items-center gap-1 font-mono text-foreground underline-offset-2 hover:underline">
                    <span class="truncate">{savedId()}</span><IconExternalLink class="size-3.5 shrink-0" />
                  </a>
                  <Show when={status()?.spreadsheet_is_default}><Badge variant="secondary">{t('settings.sheetsConnection.spreadsheet.default')}</Badge></Show>
                </div>
                <SpreadsheetCheck />
                <Show when={showGrantAccess() || (connected() && changed() && currentVerification()?.result === 'excel_requires_pick')}>
                  <div class="space-y-2 rounded-md border border-dashed p-3">
                    <p class="text-sm">{showGrantAccess() ? t('settings.sheetsConnection.excel.explainAccess') : t('settings.sheetsConnection.excel.explainPick')}</p>
                    <Show when={showGrantAccess()} fallback={
                      <Button size="sm" disabled={busy() || !canTrigger()} onClick={() => void pickFile()}>{busy() ? t('settings.sheetsConnection.pending') : t('settings.sheetsConnection.excel.pick')}</Button>
                    }>
                      <Button size="sm" disabled={!canAuthorize()} onClick={() => authorize(true)}>{busy() ? t('settings.sheetsConnection.pending') : t('settings.sheetsConnection.excel.grant')}</Button>
                    </Show>
                  </div>
                </Show>
                <Show when={connected() && changed()}>
                  <div class="flex flex-wrap gap-2">
                    <Button size="sm" disabled={busy() || !verified() || !canTrigger()} onClick={() => void save()}>{busy() ? t('settings.sheetsConnection.pending') : t('settings.sheetsConnection.spreadsheet.save')}</Button>
                    <Button size="sm" variant="ghost" disabled={busy()} onClick={revert}>{t('settings.sheetsConnection.spreadsheet.revert')}</Button>
                  </div>
                </Show>
                <Show when={saveVerdict()}>{(v) => <p role="alert" class="text-sm text-destructive">{t('settings.sheetsConnection.spreadsheet.notSaved')} {verdictMessage(v())}</p>}</Show>
              </div>
              <SheetTabs />

              <div class="flex flex-wrap gap-2">
                <Button size="sm" variant={connected() ? 'outline' : 'default'} disabled={!canAuthorize() || invalidInput()} onClick={() => authorize(false)}>
                  {busy() ? t('settings.sheetsConnection.pending') : status()?.state === 'not_connected' ? t('settings.sheetsConnection.connect') : t('settings.sheetsConnection.reconnect')}
                </Button>
                <Show when={connected() || status()?.state === 'reconnect_required'}><Button size="sm" variant="outline" disabled={busy()} onClick={() => setConfirming(true)}>{t('settings.sheetsConnection.disconnect')}</Button></Show>
              </div>
              <Show when={!canTrigger()}><p class="text-sm text-muted-foreground">{t('settings.sheetsConnection.triggerRequired')}</p></Show>
              <Show when={message()}><p role="status" class="text-sm">{message()}</p></Show>
              <Show when={failed()}><p role="alert" class="text-sm text-destructive">{t('settings.sheetsConnection.actionFailed')}</p></Show>
            </Show>
            </Show>
          </Show>
        </CardContent>
        <AlertDialog open={confirming()} onOpenChange={setConfirming}><AlertDialogContent>
          <AlertDialogTitle>{t('settings.sheetsConnection.disconnect')}</AlertDialogTitle><AlertDialogDescription>{t('settings.sheetsConnection.confirm')}</AlertDialogDescription>
          <div class="mt-4 flex flex-wrap justify-end gap-2"><Button variant="outline" disabled={busy()} onClick={() => setConfirming(false)}>{t('common.cancel')}</Button><Button variant="destructive" disabled={busy()} onClick={() => void disconnect()}>{t('settings.sheetsConnection.disconnect')}</Button></div>
        </AlertDialogContent></AlertDialog>
    </Card>
  );
};
