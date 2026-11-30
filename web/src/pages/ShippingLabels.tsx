import { type Component, createSignal, createResource, createEffect, createMemo, onCleanup, untrack, Show, For } from 'solid-js';
import { A, useSearchParams } from '@solidjs/router';
import {
  IconSearch,
  IconPlus,
  IconMinus,
  IconTrash,
  IconPrinter,
  IconAlertTriangle,
  IconBuildingHospital,
  IconExternalLink,
  IconCheck,
  IconLoader2,
  IconPackage,
} from '@tabler/icons-solidjs';
import { useI18n } from '~/i18n';
import { useAuth } from '~/auth';
import { ROUTES, canAccessRoute, customerDetailPath } from '~/routes';
import { getCustomers, getCustomerByName, getSenderInfo } from '~/api';
import type { CustomerSummary, ShippingLabelItem } from '~/types';
import { Card, CardHeader, CardTitle, CardDescription, CardContent } from '~/components/ui/card';
import { TextField, TextFieldInput, TextFieldLabel } from '~/components/ui/text-field';
import { Button } from '~/components/ui/button';
import { Alert, AlertTitle, AlertDescription } from '~/components/ui/alert';
import { DataTable } from '~/components/DataTable';
import {
  TableHeader,
  TableBody,
  TableHead,
  TableRow,
  TableCell,
} from '~/components/ui/table';
import { Separator } from '~/components/ui/separator';

interface QueueEntry extends ShippingLabelItem {
  selected: boolean;
  hydrating?: boolean;
}

interface LabelDimensions {
  widthMm: number;
  heightMm: number;
}

const LABEL_SIZE_STORAGE_KEY = 'warehouse-ui-shipping-label-size';
const DEFAULT_DIMENSIONS: LabelDimensions = { widthMm: 100, heightMm: 150 };
const SIZE_PRESETS: readonly { label: string; widthMm: number; heightMm: number }[] = [
  { label: '100 × 150 mm', widthMm: 100, heightMm: 150 },
  { label: '100 × 100 mm', widthMm: 100, heightMm: 100 },
  { label: '75 × 100 mm', widthMm: 75, heightMm: 100 },
];

function loadSavedDimensions(): LabelDimensions {
  if (typeof window === 'undefined') return DEFAULT_DIMENSIONS;
  try {
    const raw = window.localStorage.getItem(LABEL_SIZE_STORAGE_KEY);
    if (!raw) return DEFAULT_DIMENSIONS;
    const parsed = JSON.parse(raw) as Partial<LabelDimensions>;
    const w = Number(parsed.widthMm);
    const h = Number(parsed.heightMm);
    if (Number.isFinite(w) && w >= 30 && w <= 300 && Number.isFinite(h) && h >= 30 && h <= 300) {
      return { widthMm: w, heightMm: h };
    }
  } catch {
    // ignore corrupt localStorage
  }
  return DEFAULT_DIMENSIONS;
}

function formatContactLine(name?: string, phone?: string): string {
  const n = (name || '').trim();
  const p = (phone || '').trim();
  if (n && p) return `${n} (${p})`;
  return n || p || '';
}

export const ShippingLabels: Component = () => {
  const { t } = useI18n();
  const auth = useAuth();
  const [searchParams, setSearchParams] = useSearchParams();

  const [senderInfo] = createResource(() => auth.canAny('shipping:print', 'system:read'), getSenderInfo);

  const initialDims = loadSavedDimensions();
  const [widthMm, setWidthMm] = createSignal(initialDims.widthMm);
  const [heightMm, setHeightMm] = createSignal(initialDims.heightMm);

  createEffect(() => {
    const w = Math.max(30, Math.min(300, Math.round(widthMm() || DEFAULT_DIMENSIONS.widthMm)));
    const h = Math.max(30, Math.min(300, Math.round(heightMm() || DEFAULT_DIMENSIONS.heightMm)));
    if (typeof window !== 'undefined') {
      window.localStorage.setItem(LABEL_SIZE_STORAGE_KEY, JSON.stringify({ widthMm: w, heightMm: h }));
    }

    let styleEl = document.getElementById('dynamic-print-css') as HTMLStyleElement | null;
    if (!styleEl) {
      styleEl = document.createElement('style');
      styleEl.id = 'dynamic-print-css';
      document.head.appendChild(styleEl);
    }
    styleEl.innerHTML = `
      @page {
        size: ${w}mm ${h}mm;
        margin: 0;
      }
    `;
  });
  onCleanup(() => {
    const styleEl = document.getElementById('dynamic-print-css');
    if (styleEl) styleEl.innerHTML = '';
  });

  const [queue, setQueue] = createSignal<QueueEntry[]>([]);
  const [searchTerm, setSearchTerm] = createSignal('');
  const [searchResults, setSearchResults] = createSignal<CustomerSummary[]>([]);
  const [searching, setSearching] = createSignal(false);
  const [dropdownOpen, setDropdownOpen] = createSignal(false);
  let searchTimer: number | undefined;
  let searchGen = 0;

  onCleanup(() => {
    window.clearTimeout(searchTimer);
  });

  const runSearch = (query: string) => {
    if (!auth.can('customer:read')) return;
    window.clearTimeout(searchTimer);
    const trimmed = query.trim();
    if (!trimmed) {
      setSearchResults([]);
      setSearching(false);
      return;
    }
    setSearching(true);
    const gen = ++searchGen;
    searchTimer = window.setTimeout(async () => {
      try {
        const res = await getCustomers({ search: trimmed, limit: 12, offset: 0 });
        if (gen !== searchGen) return;
        setSearchResults(res.customers);
      } catch {
        if (gen !== searchGen) return;
        setSearchResults([]);
      } finally {
        if (gen === searchGen) setSearching(false);
      }
    }, 220);
  };

  const addCustomerSummaryToQueue = (c: CustomerSummary) => {
    setQueue((prev) => {
      const idx = prev.findIndex((item) => item.customer.toLowerCase() === c.name.toLowerCase());
      if (idx >= 0) {
        return prev.map((item, i) =>
          i === idx
            ? {
                ...item,
                selected: true,
                quantity: item.quantity + 1,
                area: c.area || item.area,
                address: c.address ?? item.address,
                recipient_name: c.recipient_name ?? item.recipient_name,
                recipient_phone: c.recipient_phone ?? item.recipient_phone,
                hydrating: false,
              }
            : item
        );
      }
      return [
        ...prev,
        {
          customer: c.name,
          area: c.area || '',
          address: c.address || '',
          recipient_name: c.recipient_name || '',
          recipient_phone: c.recipient_phone || '',
          quantity: 1,
          selected: true,
          hydrating: false,
        },
      ];
    });
  };

  const addCustomerNameAndHydrate = async (rawName: string) => {
    const trimmed = rawName.trim();
    if (!trimmed) return;

    const already = queue().some((item) => item.customer.toLowerCase() === trimmed.toLowerCase());
    if (already) {
      setQueue((prev) =>
        prev.map((item) =>
          item.customer.toLowerCase() === trimmed.toLowerCase()
            ? { ...item, selected: true, quantity: item.quantity + 1 }
            : item
        )
      );
      return;
    }

    const canFetch = auth.can('customer:read');
    setQueue((prev) => [
      ...prev,
      {
        customer: trimmed,
        area: '',
        address: '',
        recipient_name: '',
        recipient_phone: '',
        quantity: 1,
        selected: true,
        hydrating: canFetch,
      },
    ]);

    if (!canFetch) return;
    try {
      const detail = await getCustomerByName(trimmed);
      setQueue((prev) =>
        prev.map((item) =>
          item.customer.toLowerCase() === trimmed.toLowerCase()
            ? {
                ...item,
                customer: detail.name || item.customer,
                area: detail.area || '',
                address: detail.address || '',
                recipient_name: detail.recipient_name || '',
                recipient_phone: detail.recipient_phone || '',
                hydrating: false,
              }
            : item
        )
      );
    } catch {
      setQueue((prev) =>
        prev.map((item) =>
          item.customer.toLowerCase() === trimmed.toLowerCase()
            ? { ...item, hydrating: false }
            : item
        )
      );
    }
  };

  // Hydrate queue from URL query params (?customers=A,B or ?add=A) without mutating router state mid-transition
  let lastHandledQuery = '';
  createEffect(() => {
    const rawCustomers = searchParams.customers;
    const rawAdd = searchParams.add;
    if (!rawCustomers && !rawAdd) {
      lastHandledQuery = '';
      return;
    }

    const queryKey = JSON.stringify([rawCustomers ?? null, rawAdd ?? null]);
    if (queryKey === lastHandledQuery) return;
    lastHandledQuery = queryKey;

    const names: string[] = [];
    const seen = new Set<string>();
    const pushName = (val: string) => {
      const trimmed = val.trim();
      if (!trimmed) return;
      const key = trimmed.toLowerCase();
      if (seen.has(key)) return;
      seen.add(key);
      names.push(trimmed);
    };

    if (rawCustomers) {
      const list = Array.isArray(rawCustomers) ? rawCustomers : [rawCustomers];
      for (const chunk of list) {
        for (const part of chunk.split(',')) {
          pushName(part);
        }
      }
    }
    if (rawAdd) {
      const list = Array.isArray(rawAdd) ? rawAdd : [rawAdd];
      for (const item of list) {
        pushName(item);
      }
    }

    untrack(() => {
      for (const name of names) {
        void addCustomerNameAndHydrate(name);
      }
    });
  });

  const updateQuantity = (customerName: string, nextQty: number) => {
    const clamped = Math.max(1, Math.min(999, Math.floor(nextQty) || 1));
    setQueue((prev) =>
      prev.map((item) =>
        item.customer === customerName ? { ...item, quantity: clamped } : item
      )
    );
  };

  const toggleItemSelected = (customerName: string) => {
    setQueue((prev) =>
      prev.map((item) =>
        item.customer === customerName ? { ...item, selected: !item.selected } : item
      )
    );
  };

  const removeQueueItem = (customerName: string) => {
    setQueue((prev) => prev.filter((item) => item.customer !== customerName));
  };

  const allSelected = createMemo(() => queue().length > 0 && queue().every((item) => item.selected));

  const toggleAllSelected = (selected: boolean) => {
    setQueue((prev) => prev.map((item) => ({ ...item, selected })));
  };

  const expandedStickers = createMemo(() => {
    const stickers: Array<{
      item: QueueEntry;
      packageIndex: number;
      totalPackages: number;
    }> = [];
    for (const item of queue()) {
      if (!item.selected) continue;
      const total = Math.max(1, Math.floor(item.quantity || 1));
      for (let i = 1; i <= total; i++) {
        stickers.push({ item, packageIndex: i, totalPackages: total });
      }
    }
    return stickers;
  });

  const senderIncomplete = createMemo(() => {
    const s = senderInfo();
    if (!s) return false;
    return !s.company_name.trim() || !s.address.trim();
  });

  const safeWidthMm = () => Math.max(30, Math.min(300, Number(widthMm()) || DEFAULT_DIMENSIONS.widthMm));
  const safeHeightMm = () => Math.max(30, Math.min(300, Number(heightMm()) || DEFAULT_DIMENSIONS.heightMm));

  return (
    <div class="shipping-print-root flex flex-1 flex-col gap-6 min-w-0">
      {/* Header Toolbar */}
      <div class="no-print flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3">
        <div>
          <h1 class="text-xl font-semibold tracking-tight">{t('shippingLabels.title')}</h1>
          <p class="text-xs text-muted-foreground">{t('shippingLabels.subtitle')}</p>
        </div>

        <div class="flex items-center gap-2">
          <Button
            type="button"
            size="sm"
            class="gap-1.5 h-9"
            disabled={expandedStickers().length === 0}
            onClick={() => window.print()}
          >
            <IconPrinter class="size-4" />
            <span>
              {t('shippingLabels.printBtn', { count: expandedStickers().length })}
            </span>
          </Button>
        </div>
      </div>

      {/* Main 2-column Workspace */}
      <div class="grid gap-6 lg:grid-cols-[minmax(0,1.05fr)_minmax(0,0.95fr)] items-start min-w-0">
        {/* Left Panel: Print Queue */}
        <Card class="no-print min-w-0">
          <CardHeader class="pb-4">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div>
                <CardTitle class="text-base font-semibold">{t('shippingLabels.queueTitle')}</CardTitle>
                <CardDescription>
                  {t('shippingLabels.queueDesc', {
                    customers: queue().length,
                    stickers: expandedStickers().length,
                  })}
                </CardDescription>
              </div>
              <Show when={queue().length > 0}>
                <div class="flex items-center gap-1.5">
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    class="h-8 text-xs"
                    onClick={() => toggleAllSelected(!allSelected())}
                  >
                    {allSelected() ? t('barcode.deselectAll') : t('barcode.selectAll')}
                  </Button>
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    class="h-8 text-xs text-destructive hover:text-destructive"
                    onClick={() => {
                      setQueue([]);
                      if (searchParams.customers || searchParams.add) {
                        setSearchParams({ customers: undefined, add: undefined }, { replace: true });
                      }
                    }}
                  >
                    {t('barcode.clearAll')}
                  </Button>
                </div>
              </Show>
            </div>
          </CardHeader>

          <CardContent class="space-y-4">
            {/* Customer Search & Add */}
            <div class="relative">
              <div class="flex gap-2">
                <div class="relative flex-1">
                  <TextField
                    value={searchTerm()}
                    onChange={(val) => {
                      setSearchTerm(val);
                      setDropdownOpen(true);
                      runSearch(val);
                    }}
                  >
                    <div class="relative flex items-center">
                      <IconSearch class="absolute left-3 size-4 text-muted-foreground pointer-events-none" />
                      <TextFieldInput
                        placeholder={
                          auth.can('customer:read')
                            ? t('shippingLabels.searchCustomerPlaceholder')
                            : t('shippingLabels.manualCustomerPlaceholder')
                        }
                        class="pl-9 h-10 text-sm"
                        onFocus={() => {
                          if (searchTerm().trim()) setDropdownOpen(true);
                        }}
                        onKeyDown={(e) => {
                          if (e.key === 'Enter') {
                            e.preventDefault();
                            const trimmed = searchTerm().trim();
                            if (!trimmed) return;
                            const exact = searchResults().find(
                              (c) => c.name.toLowerCase() === trimmed.toLowerCase()
                            );
                            if (exact) {
                              addCustomerSummaryToQueue(exact);
                            } else {
                              void addCustomerNameAndHydrate(trimmed);
                            }
                            setSearchTerm('');
                            setSearchResults([]);
                            setDropdownOpen(false);
                          } else if (e.key === 'Escape') {
                            setDropdownOpen(false);
                          }
                        }}
                      />
                    </div>
                  </TextField>
                </div>
                <Button
                  type="button"
                  variant="outline"
                  class="h-10 gap-1.5 shrink-0"
                  disabled={!searchTerm().trim()}
                  onClick={() => {
                    const trimmed = searchTerm().trim();
                    if (!trimmed) return;
                    const exact = searchResults().find(
                      (c) => c.name.toLowerCase() === trimmed.toLowerCase()
                    );
                    if (exact) {
                      addCustomerSummaryToQueue(exact);
                    } else {
                      void addCustomerNameAndHydrate(trimmed);
                    }
                    setSearchTerm('');
                    setSearchResults([]);
                    setDropdownOpen(false);
                  }}
                >
                  <IconPlus class="size-4" />
                  <span class="hidden sm:inline">{t('shippingLabels.addBtn')}</span>
                </Button>
              </div>

              <Show when={dropdownOpen() && auth.can('customer:read') && searchTerm().trim().length > 0}>
                <div class="absolute z-30 mt-1 w-full rounded-md border bg-popover text-popover-foreground shadow-md max-h-64 overflow-y-auto">
                  <Show
                    when={!searching()}
                    fallback={
                      <div class="flex items-center gap-2 px-3 py-3 text-xs text-muted-foreground">
                        <IconLoader2 class="size-3.5 animate-spin" />
                        <span>{t('common.loading')}</span>
                      </div>
                    }
                  >
                    <Show
                      when={searchResults().length > 0}
                      fallback={
                        <button
                          type="button"
                          class="w-full px-3 py-2.5 text-left text-xs hover:bg-accent flex items-center justify-between gap-2"
                          onClick={() => {
                            void addCustomerNameAndHydrate(searchTerm());
                            setSearchTerm('');
                            setSearchResults([]);
                            setDropdownOpen(false);
                          }}
                        >
                          <span>{t('shippingLabels.addCustomName', { name: searchTerm().trim() })}</span>
                          <IconPlus class="size-3.5 shrink-0" />
                        </button>
                      }
                    >
                      <For each={searchResults()}>
                        {(cust) => (
                          <button
                            type="button"
                            class="w-full px-3 py-2 text-left hover:bg-accent border-b last:border-b-0 flex items-center justify-between gap-3"
                            onClick={() => {
                              addCustomerSummaryToQueue(cust);
                              setSearchTerm('');
                              setSearchResults([]);
                              setDropdownOpen(false);
                            }}
                          >
                            <div class="min-w-0 flex-1">
                              <div class="text-sm font-medium truncate">{cust.name}</div>
                              <div class="text-[11px] text-muted-foreground truncate">
                                {cust.area || t('customers.unknownArea')}
                                <Show when={cust.address}>
                                  <span> • {cust.address}</span>
                                </Show>
                              </div>
                            </div>
                            <IconPlus class="size-4 text-muted-foreground shrink-0" />
                          </button>
                        )}
                      </For>
                    </Show>
                  </Show>
                </div>
              </Show>
            </div>

            {/* Queue Table */}
            <Show
              when={queue().length > 0}
              fallback={
                <div class="rounded-md border border-dashed py-10 px-6 text-center space-y-2">
                  <IconPackage class="size-8 mx-auto text-muted-foreground/60" />
                  <p class="text-sm font-medium text-foreground">{t('shippingLabels.emptyQueueTitle')}</p>
                  <p class="text-xs text-muted-foreground max-w-sm mx-auto">
                    {t('shippingLabels.emptyQueueDesc')}
                  </p>
                </div>
              }
            >
              <DataTable>
                <TableHeader>
                  <TableRow>
                    <TableHead class="w-10">
                      <input
                        type="checkbox"
                        aria-label={t('barcode.selectAll')}
                        checked={allSelected()}
                        onChange={(e) => toggleAllSelected(e.currentTarget.checked)}
                        class="size-4 rounded border-input cursor-pointer"
                      />
                    </TableHead>
                    <TableHead>{t('shippingLabels.colCustomer')}</TableHead>
                    <TableHead>{t('shippingLabels.colDestination')}</TableHead>
                    <TableHead class="w-32 text-center">{t('shippingLabels.colQty')}</TableHead>
                    <TableHead class="w-12 text-right" />
                  </TableRow>
                </TableHeader>
                <TableBody>
                  <For each={queue()}>
                    {(entry) => {
                      const missingContact = () => !entry.address.trim() && !entry.recipient_name.trim() && !entry.recipient_phone.trim();
                      return (
                        <TableRow data-state={entry.selected ? 'selected' : undefined}>
                          <TableCell>
                            <input
                              type="checkbox"
                              aria-label={entry.customer}
                              checked={entry.selected}
                              onChange={() => toggleItemSelected(entry.customer)}
                              class="size-4 rounded border-input cursor-pointer"
                            />
                          </TableCell>
                          <TableCell class="min-w-[160px] max-w-[220px]">
                            <div class="flex items-center gap-1.5 min-w-0">
                              <IconBuildingHospital class="size-3.5 text-muted-foreground shrink-0" />
                              <Show
                                when={auth.can('customer:read')}
                                fallback={<span class="text-sm font-medium truncate">{entry.customer}</span>}
                              >
                                <A
                                  href={customerDetailPath(entry.customer)}
                                  class="text-sm font-medium truncate hover:underline text-foreground"
                                >
                                  {entry.customer}
                                </A>
                              </Show>
                            </div>
                            <div class="text-[11px] text-muted-foreground truncate mt-0.5">
                              {entry.area || t('customers.unknownArea')}
                            </div>
                          </TableCell>
                          <TableCell class="min-w-[160px] max-w-[240px]">
                            <Show
                              when={!entry.hydrating}
                              fallback={
                                <span class="inline-flex items-center gap-1 text-xs text-muted-foreground">
                                  <IconLoader2 class="size-3 animate-spin" /> {t('common.loading')}
                                </span>
                              }
                            >
                              <Show
                                when={!missingContact()}
                                fallback={
                                  <div class="flex items-center gap-1.5 text-[11px] text-status-proses">
                                    <IconAlertTriangle class="size-3.5 shrink-0" />
                                    <span>{t('shippingLabels.noAddressSaved')}</span>
                                  </div>
                                }
                              >
                                <div class="text-xs truncate" title={entry.address}>
                                  {entry.address || '-'}
                                </div>
                                <div class="text-[11px] text-muted-foreground truncate">
                                  {formatContactLine(entry.recipient_name, entry.recipient_phone) || '-'}
                                </div>
                              </Show>
                            </Show>
                          </TableCell>
                          <TableCell>
                            <div class="flex items-center justify-center gap-1">
                              <Button
                                type="button"
                                variant="outline"
                                size="icon"
                                class="size-7"
                                aria-label={t('deliveryFlow.decreaseQty')}
                                onClick={() => updateQuantity(entry.customer, entry.quantity - 1)}
                                disabled={entry.quantity <= 1}
                              >
                                <IconMinus class="size-3" />
                              </Button>
                              <input
                                type="number"
                                min={1}
                                max={999}
                                value={entry.quantity}
                                onInput={(e) => updateQuantity(entry.customer, parseInt(e.currentTarget.value, 10))}
                                class="h-7 w-12 rounded-md border border-input bg-background text-center text-xs font-mono font-semibold"
                                aria-label={t('shippingLabels.colQty')}
                              />
                              <Button
                                type="button"
                                variant="outline"
                                size="icon"
                                class="size-7"
                                aria-label={t('deliveryFlow.increaseQty')}
                                onClick={() => updateQuantity(entry.customer, entry.quantity + 1)}
                              >
                                <IconPlus class="size-3" />
                              </Button>
                            </div>
                          </TableCell>
                          <TableCell class="text-right">
                            <Button
                              type="button"
                              variant="ghost"
                              size="icon"
                              class="size-7 text-muted-foreground hover:text-destructive"
                              aria-label={t('common.delete')}
                              onClick={() => removeQueueItem(entry.customer)}
                            >
                              <IconTrash class="size-3.5" />
                            </Button>
                          </TableCell>
                        </TableRow>
                      );
                    }}
                  </For>
                </TableBody>
              </DataTable>
            </Show>
          </CardContent>
        </Card>

        {/* Right Panel: Size Config + Sender Status + Print Preview */}
        <div class="flex flex-col gap-4 min-w-0">
          {/* Size & Sender Info Controls */}
          <Card class="no-print">
            <CardHeader class="pb-3">
              <CardTitle class="text-base font-semibold">{t('shippingLabels.settingsTitle')}</CardTitle>
              <CardDescription>{t('shippingLabels.settingsDesc')}</CardDescription>
            </CardHeader>
            <CardContent class="space-y-4">
              {/* Size Presets & Custom Dimensions */}
              <div class="space-y-2">
                <div class="flex flex-wrap gap-1.5">
                  <For each={SIZE_PRESETS}>
                    {(preset) => {
                      const active = () =>
                        safeWidthMm() === preset.widthMm && safeHeightMm() === preset.heightMm;
                      return (
                        <Button
                          type="button"
                          variant={active() ? 'default' : 'outline'}
                          size="sm"
                          class="h-7 text-xs px-2.5"
                          onClick={() => {
                            setWidthMm(preset.widthMm);
                            setHeightMm(preset.heightMm);
                          }}
                        >
                          {preset.label}
                        </Button>
                      );
                    }}
                  </For>
                </div>

                <div class="grid grid-cols-2 gap-3">
                  <TextField
                    value={String(widthMm())}
                    onChange={(val) => {
                      const n = parseFloat(val);
                      if (!Number.isNaN(n)) setWidthMm(n);
                    }}
                  >
                    <TextFieldLabel class="text-xs font-semibold">
                      {t('shippingLabels.widthMm')}
                    </TextFieldLabel>
                    <TextFieldInput type="number" min={30} max={300} class="h-9 text-xs font-mono" />
                  </TextField>

                  <TextField
                    value={String(heightMm())}
                    onChange={(val) => {
                      const n = parseFloat(val);
                      if (!Number.isNaN(n)) setHeightMm(n);
                    }}
                  >
                    <TextFieldLabel class="text-xs font-semibold">
                      {t('shippingLabels.heightMm')}
                    </TextFieldLabel>
                    <TextFieldInput type="number" min={30} max={300} class="h-9 text-xs font-mono" />
                  </TextField>
                </div>
              </div>

              <Separator />

              {/* Sender Info Summary / Incomplete Warning */}
              <Show
                when={!senderInfo.loading}
                fallback={<div class="text-xs text-muted-foreground">{t('common.loading')}</div>}
              >
                <Show
                  when={!senderIncomplete()}
                  fallback={
                    <Alert class="border-status-proses/40 bg-status-proses/10">
                      <IconAlertTriangle class="size-4 text-status-proses" />
                      <AlertTitle class="text-xs font-semibold">{t('shippingLabels.senderIncompleteTitle')}</AlertTitle>
                      <AlertDescription class="text-xs space-y-2">
                        <p>{t('shippingLabels.senderIncompleteDesc')}</p>
                        <Show when={canAccessRoute(auth, ROUTES.settings) && auth.can('system:read')}>
                          <Button as={A} href={ROUTES.settings} variant="outline" size="sm" class="h-7 text-xs gap-1">
                            <span>{t('shippingLabels.configureSenderLink')}</span>
                            <IconExternalLink class="size-3" />
                          </Button>
                        </Show>
                      </AlertDescription>
                    </Alert>
                  }
                >
                  <div class="rounded-md bg-muted/40 p-3 space-y-1 text-xs">
                    <div class="flex items-center justify-between gap-2">
                      <span class="font-semibold text-muted-foreground uppercase tracking-wider text-[10px]">
                        {t('shippingLabels.senderSummaryLabel')}
                      </span>
                      <span class="inline-flex items-center gap-1 text-[11px] text-status-selesai font-medium">
                        <IconCheck class="size-3" /> {t('shippingLabels.senderReady')}
                      </span>
                    </div>
                    <div class="font-semibold text-foreground">{senderInfo()?.company_name}</div>
                    <div class="text-muted-foreground whitespace-pre-line">{senderInfo()?.address}</div>
                    <Show when={formatContactLine(senderInfo()?.name, senderInfo()?.phone)}>
                      <div class="text-muted-foreground">
                        {formatContactLine(senderInfo()?.name, senderInfo()?.phone)}
                      </div>
                    </Show>
                  </div>
                </Show>
              </Show>
            </CardContent>
          </Card>

          {/* Live Print Preview / Actual Print Sheets */}
          <div class="preview-pane rounded-md border bg-muted/40 p-4 md:p-6 overflow-auto max-h-[75vh]">
            <Show
              when={expandedStickers().length > 0}
              fallback={
                <div class="no-print py-12 text-center text-xs text-muted-foreground">
                  {t('shippingLabels.previewEmpty')}
                </div>
              }
            >
              <div class="sheet-wrapper flex flex-col items-center">
                <For each={expandedStickers()}>
                  {(sticker) => {
                    const s = () => senderInfo();
                    const senderContact = () => formatContactLine(s()?.name, s()?.phone);
                    const recipientContact = () =>
                      formatContactLine(sticker.item.recipient_name, sticker.item.recipient_phone);

                    return (
                      <div
                        class="print-sheet bg-white text-black border border-border/80 flex flex-col justify-between"
                        style={{
                          width: `${safeWidthMm()}mm`,
                          height: `${safeHeightMm()}mm`,
                          padding: '6mm',
                          'box-sizing': 'border-box',
                          'font-family': 'Inter, Arial, sans-serif',
                        }}
                      >
                        <div class="flex flex-col gap-3 min-h-0">
                          {/* PENGIRIM */}
                          <div class="border-b border-black/25 pb-2.5 space-y-0.5">
                            <div
                              class="font-bold tracking-wider uppercase text-black/70"
                              style={{ 'font-size': '8.5pt' }}
                            >
                              {t('shippingLabels.senderHeader')}
                            </div>
                            <div
                              class="font-bold leading-snug text-black"
                              style={{ 'font-size': '10.5pt' }}
                            >
                              {s()?.company_name || '-'}
                            </div>
                            <Show when={s()?.address}>
                              <div
                                class="leading-snug text-black/90 whitespace-pre-line break-words"
                                style={{ 'font-size': '9pt' }}
                              >
                                {s()?.address}
                              </div>
                            </Show>
                            <Show when={senderContact()}>
                              <div
                                class="font-medium leading-snug text-black/90"
                                style={{ 'font-size': '9pt' }}
                              >
                                {senderContact()}
                              </div>
                            </Show>
                          </div>

                          {/* PENERIMA */}
                          <div class="space-y-1">
                            <div
                              class="font-bold tracking-wider uppercase text-black/70"
                              style={{ 'font-size': '8.5pt' }}
                            >
                              {t('shippingLabels.recipientHeader')}
                            </div>
                            <div
                              class="font-bold leading-snug text-black break-words"
                              style={{ 'font-size': '12pt' }}
                            >
                              {sticker.item.customer}
                            </div>
                            <Show when={sticker.item.address}>
                              <div
                                class="leading-snug text-black/90 whitespace-pre-line break-words"
                                style={{ 'font-size': '9.5pt' }}
                              >
                                {sticker.item.address}
                              </div>
                            </Show>
                            <Show when={recipientContact()}>
                              <div
                                class="font-semibold leading-snug text-black"
                                style={{ 'font-size': '9.5pt' }}
                              >
                                {recipientContact()}
                              </div>
                            </Show>
                          </div>
                        </div>

                        {/* Package Number Footer (only when quantity > 1) */}
                        <Show when={sticker.totalPackages > 1}>
                          <div class="flex justify-end items-end pt-2">
                            <span
                              class="font-mono font-bold border border-black px-2 py-0.5 rounded-sm"
                              style={{ 'font-size': '10pt' }}
                            >
                              {sticker.packageIndex}/{sticker.totalPackages}
                            </span>
                          </div>
                        </Show>
                      </div>
                    );
                  }}
                </For>
              </div>
            </Show>
          </div>
        </div>
      </div>
    </div>
  );
};
