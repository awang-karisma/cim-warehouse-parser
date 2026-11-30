import { useI18n } from '~/i18n';
import { useAuth } from '~/auth';
import { canAccessRoute, ROUTES, customerDetailPath, shippingLabelsAddPath, shippingLabelsCustomersPath } from '~/routes';
import {
  type Component,
  createSignal,
  createResource,
  createEffect,
  onCleanup,
  untrack,
  Show,
  For,
  createMemo,
} from 'solid-js';
import { A, useNavigate } from '@solidjs/router';
import {
  IconSearch,
  IconBuildingHospital,
  IconArrowRight,
  IconEdit,
  IconLoader2,
  IconAlertCircle,
  IconMapPin,
  IconLayoutGrid,
  IconLayoutList,
  IconPrinter,
  IconEye,
} from '@tabler/icons-solidjs';
import { getCustomers, getCustomerAliases, setCustomerLocation, setCustomerAlias, getAreas } from '../api';
import type { CustomerSummary } from '../types';
import { AreaCombobox } from '~/components/AreaCombobox';
import { CustomerLocationPicker, parseCoordinatePair } from '~/components/CustomerLocationPicker';
import { Card, CardHeader, CardTitle, CardContent, CardFooter } from '~/components/ui/card';
import { TextField, TextFieldInput, TextFieldLabel } from '~/components/ui/text-field';
import { Button } from '~/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from '~/components/ui/dialog';
import {
  Select,
  SelectValue,
  SelectTrigger,
  SelectContent,
  SelectItem,
} from '~/components/ui/select';
import { Alert, AlertTitle, AlertDescription } from '~/components/ui/alert';
import { Separator } from '~/components/ui/separator';
import { Skeleton } from '~/components/ui/skeleton';
import { Badge } from '../components/Badge';
import { DataTable } from '~/components/DataTable';
import {
  TableHeader,
  TableBody,
  TableHead,
  TableRow,
  TableCell,
} from '~/components/ui/table';
import { SortableTableHead } from '~/components/SortableTableHead';
import { sortRows, nextSortState, type SortState } from '~/utils/tableSorting';
import { createUrlFilter } from '../utils/tableFilters';

const CUSTOMERS_VIEW_STORAGE_KEY = 'warehouse-ui-customers-view';

export const Customers: Component = () => {
  const { t, formatDate } = useI18n();
  const auth = useAuth();
  const navigate = useNavigate();
  const filters = createUrlFilter({
    search: {
      key: 'search',
      defaultValue: '',
      parse: (v) => v ?? '',
      serialize: (v) => v || null,
      debounceMs: 300,
    },
    area: {
      key: 'area',
      defaultValue: '',
      parse: (v) => v ?? '',
      serialize: (v) => v || null,
    },
  });
  const PAGE_SIZE = 24;

  const [viewMode, setViewMode] = createSignal<'card' | 'list'>(
    typeof window !== 'undefined' && window.localStorage.getItem(CUSTOMERS_VIEW_STORAGE_KEY) === 'list'
      ? 'list'
      : 'card'
  );
  const handleSetViewMode = (mode: 'card' | 'list') => {
    setViewMode(mode);
    if (typeof window !== 'undefined') {
      window.localStorage.setItem(CUSTOMERS_VIEW_STORAGE_KEY, mode);
    }
  };

  const [selectedCustomers, setSelectedCustomers] = createSignal<Set<string>>(new Set());
  const [sortState, setSortState] = createSignal<SortState>({ field: 'total_orders', direction: 'desc' });

  const [customers, setCustomers] = createSignal<CustomerSummary[]>([]);
  const [total, setTotal] = createSignal<number | null>(null);
  const [isLoadingInitial, setIsLoadingInitial] = createSignal(true);
  const [isLoadingMore, setIsLoadingMore] = createSignal(false);
  const [loadError, setLoadError] = createSignal<string | null>(null);
  const [initialError, setInitialError] = createSignal<string | null>(null);

  let searchGeneration = 0;
  let inFlightOffset: number | null = null;
  let sentinelEl: HTMLDivElement | null = null;
  let observer: IntersectionObserver | null = null;

  const fetchInitial = async (searchTerm: string, areaTerm: string) => {
    const gen = ++searchGeneration;
    inFlightOffset = 0;
    setIsLoadingInitial(true);
    setIsLoadingMore(false);
    setLoadError(null);
    setInitialError(null);
    setCustomers([]);
    setTotal(null);

    if (observer) {
      observer.disconnect();
    }
    sentinelEl = null;

    try {
      const res = await getCustomers({ search: searchTerm, area: areaTerm, limit: PAGE_SIZE, offset: 0 });
      if (gen !== searchGeneration) return;

      setCustomers(res.customers);
      setTotal(res.total);
    } catch (err: unknown) {
      if (gen !== searchGeneration) return;
      const msg = err instanceof Error ? err.message : t('customers.loadError');
      setInitialError(msg);
      setCustomers([]);
      setTotal(0);
    } finally {
      if (gen === searchGeneration) {
        setIsLoadingInitial(false);
        setIsLoadingMore(false);
        inFlightOffset = null;
      }
    }
  };

  createEffect(() => {
    const term = filters.debouncedValues.search();
    const areaTerm = filters.values.area();
    untrack(() => {
      fetchInitial(term, areaTerm);
    });
  });

  const loadMore = async () => {
    const currentTotal = total();
    const currentList = customers();
    const currentGen = searchGeneration;
    const currentSearch = filters.debouncedValues.search();
    const currentArea = filters.values.area();
    if (
      isLoadingInitial() ||
      isLoadingMore() ||
      currentTotal === null ||
      currentList.length >= currentTotal ||
      inFlightOffset !== null
    ) {
      return;
    }

    const offsetToFetch = currentList.length;
    inFlightOffset = offsetToFetch;
    setIsLoadingMore(true);
    setLoadError(null);

    try {
      const res = await getCustomers({
        search: currentSearch,
        area: currentArea,
        limit: PAGE_SIZE,
        offset: offsetToFetch,
      });

      if (currentGen !== searchGeneration) return;
      let freshCount = 0;
      setCustomers((prev) => {
        const existingNames = new Set(prev.map((c) => c.name));
        const fresh = res.customers.filter((c) => !existingNames.has(c.name));
        freshCount = fresh.length;
        if (freshCount === 0) {
          return prev;
        }
        return [...prev, ...fresh];
      });
      setTotal(res.total);

      if (
        observer &&
        sentinelEl &&
        freshCount > 0 &&
        res.total > offsetToFetch + freshCount
      ) {
        observer.unobserve(sentinelEl);
        observer.observe(sentinelEl);
      }
    } catch (err: unknown) {
      if (currentGen !== searchGeneration) return;
      const msg = err instanceof Error ? err.message : t('customers.loadMoreError');
      setLoadError(msg);
    } finally {
      if (currentGen === searchGeneration) {
        setIsLoadingMore(false);
        inFlightOffset = null;
      }
    }
  };

  const setSentinelRef = (el: HTMLDivElement) => {
    sentinelEl = el;
    if (typeof IntersectionObserver !== 'undefined') {
      if (!observer) {
        observer = new IntersectionObserver(
          (entries) => {
            const entry = entries[0];
            if (entry && entry.isIntersecting) {
              loadMore();
            }
          },
          { rootMargin: '300px' }
        );
      }
      observer.disconnect();
      observer.observe(el);
    }
  };

  onCleanup(() => {
    if (observer) {
      observer.disconnect();
      observer = null;
    }
  });

  const refetchCustomers = async () => {
    const gen = ++searchGeneration;
    const currentList = customers();
    const countToFetch = Math.max(PAGE_SIZE, currentList.length);
    const currentSearch = filters.debouncedValues.search();
    const currentArea = filters.values.area();

    inFlightOffset = 0;
    setIsLoadingMore(true);

    try {
      const res = await getCustomers({
        search: currentSearch,
        area: currentArea,
        limit: countToFetch,
        offset: 0,
      });

      if (gen !== searchGeneration) return;

      const refreshed = res.customers;
      const newTotal = res.total;

      const seen = new Set<string>();
      const finalCustomers: CustomerSummary[] = [];
      for (const cust of refreshed) {
        if (!seen.has(cust.name)) {
          seen.add(cust.name);
          finalCustomers.push(cust);
        }
      }

      setCustomers(finalCustomers);
      setTotal(newTotal);

      if (observer && sentinelEl && newTotal > finalCustomers.length) {
        observer.unobserve(sentinelEl);
        observer.observe(sentinelEl);
      }
    } catch (err) {
      console.error('Failed to refetch customers', err);
    } finally {
      if (gen === searchGeneration) {
        inFlightOffset = null;
        setIsLoadingMore(false);
      }
    }
  };

  const [aliasesData, { refetch: refetchAliases }] = createResource(() => auth.can('alias:read'), (allowed) => allowed ? getCustomerAliases() : undefined);
  const [areasData] = createResource(() => auth.can('area:read'), (allowed) => allowed ? getAreas() : undefined);

  // Modal state
  const [modalOpen, setModalOpen] = createSignal(false);
  const [aliasSpelling, setAliasSpelling] = createSignal('');
  const [selectedCanonical, setSelectedCanonical] = createSignal('');
  const [newCanonicalName, setNewCanonicalName] = createSignal('');
  const [aliasArea, setAliasArea] = createSignal('');
  const [locationLat, setLocationLat] = createSignal('');
  const [locationLng, setLocationLng] = createSignal('');
  const [initialHasLocation, setInitialHasLocation] = createSignal(false);
  const [isSubmitting, setIsSubmitting] = createSignal(false);
  const [errorMessage, setErrorMessage] = createSignal('');

  createEffect(() => {
    if (!auth.can('alias:write')) {
      setModalOpen(false);
      setErrorMessage('');
    }
  });

  const openEditModal = (cust: CustomerSummary) => {
    if (!auth.can('alias:write')) return;
    setAliasSpelling(cust.name);
    setAliasArea(cust.area || '');
    setErrorMessage('');
    setIsSubmitting(false);

    const groups = auth.can('alias:read') ? aliasesData()?.groups || [] : [];
    const existingGroup = groups.find(
      (g) =>
        g.canonical.toLowerCase() === cust.name.toLowerCase() ||
        g.aliases.some((a) => a.toLowerCase() === cust.name.toLowerCase())
    );

    if (existingGroup) {
      setSelectedCanonical(existingGroup.canonical);
      setNewCanonicalName('');
      if (!cust.area && existingGroup.area) {
        setAliasArea(existingGroup.area);
      }
    } else {
      setSelectedCanonical('__NEW__');
      setNewCanonicalName(cust.name);
    }

    const lat = cust.latitude ?? existingGroup?.latitude ?? null;
    const lng = cust.longitude ?? existingGroup?.longitude ?? null;
    setLocationLat(lat !== null && lat !== undefined ? String(lat) : '');
    setLocationLng(lng !== null && lng !== undefined ? String(lng) : '');
    setInitialHasLocation(lat !== null && lat !== undefined && lng !== null && lng !== undefined);

    setModalOpen(true);
  };

  const handleSaveAlias = async (e: Event) => {
    e.preventDefault();
    if (!auth.can('alias:write')) return;
    setErrorMessage('');

    const alias = aliasSpelling().trim();
    if (!alias) {
      setErrorMessage(t('customers.aliasEmptyError'));
      return;
    }

    let canonical = selectedCanonical();
    if (canonical === '__NEW__') {
      canonical = newCanonicalName().trim();
      if (!canonical) {
        setErrorMessage(t('customers.canonicalEmptyError'));
        return;
      }
    }

    const coord = parseCoordinatePair(locationLat(), locationLng());
    if (!coord.valid) {
      setErrorMessage(t(coord.errorKey || 'customers.coordRangeError'));
      return;
    }

    const isAliasChange = alias.toLowerCase() !== canonical.toLowerCase();
    const shouldUpdateLocation = !coord.empty || initialHasLocation();
    if (!isAliasChange && !shouldUpdateLocation) {
      setErrorMessage(t('customers.aliasEqualOrLocationRequired'));
      return;
    }

    const area = aliasArea().trim();

    setIsSubmitting(true);
    try {
      if (isAliasChange) {
        await setCustomerAlias(alias, canonical, area);
      }
      if (shouldUpdateLocation) {
        await setCustomerLocation(canonical, coord.lat, coord.lng);
      }
      setModalOpen(false);
      await Promise.all([refetchCustomers(), ...(auth.can('alias:read') ? [refetchAliases()] : [])]);
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : t('customers.saveAliasError');
      setErrorMessage(msg);
    } finally {
      setIsSubmitting(false);
    }
  };

  const canonicalOptions = createMemo(() => {
    const list = (auth.can('alias:read') ? aliasesData()?.groups || [] : []).map ( (g) => g.canonical);
    return [...list, t('customers.newCanonicalOption')];
  });


  const areaOptions = createMemo(() => {
    const fromApi = (areasData()?.areas || []).map((a) => a.name).filter(Boolean);
    const set = new Set(fromApi);
    for (const c of customers()) {
      if (c.area) set.add(c.area);
    }
    const currentArea = filters.values.area();
    if (currentArea) set.add(currentArea);
    return [t('customers.allAreas'), ...Array.from(set).sort((a, b) => a.localeCompare(b))];
  });

  const sortedCustomers = createMemo(() => {
    const list = customers();
    return sortRows(list, sortState(), (row, field) => {
      if (field === 'total_orders') return row.total_orders;
      if (field === 'name') return row.name;
      if (field === 'area') return row.area || '';
      if (field === 'last_order_date') return row.last_order_date || '';
      if (field === 'recipient_name') return row.recipient_name || '';
      return '';
    });
  });

  const toggleCustomerSelection = (name: string) => {
    setSelectedCustomers((prev) => {
      const next = new Set(prev);
      if (next.has(name)) {
        next.delete(name);
      } else {
        next.add(name);
      }
      return next;
    });
  };

  const allLoadedSelected = createMemo(() => {
    const list = customers();
    if (list.length === 0) return false;
    const sel = selectedCustomers();
    return list.every((c) => sel.has(c.name));
  });

  const toggleAllLoaded = (checked: boolean) => {
    const list = customers();
    setSelectedCustomers((prev) => {
      const next = new Set(prev);
      for (const c of list) {
        if (checked) {
          next.add(c.name);
        } else {
          next.delete(c.name);
        }
      }
      return next;
    });
  };

  const handlePrintSelected = () => {
    const names = Array.from(selectedCustomers());
    if (names.length === 0 || !auth.can('shipping:print')) return;
    navigate(shippingLabelsCustomersPath(names));
  };
  return (
    <div class="flex flex-1 flex-col gap-6">
      {/* Search, Area Filter & View Toggle */}
      <Card>
        <CardContent class="p-4 md:p-6">
          <div class="grid grid-cols-1 sm:grid-cols-2 lg:flex lg:items-end gap-3">
            <div class="w-full lg:flex-1">
              <TextField value={filters.values.search()} onChange={filters.setters.search}>
                <div class="relative flex items-center">
                  <IconSearch class="absolute left-3 size-4 text-muted-foreground pointer-events-none" />
                  <TextFieldInput
                    placeholder={t('customers.searchPlaceholder')}
                    class="pl-9 h-10 text-sm"
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') {
                        e.preventDefault();
                        filters.flush();
                      }
                    }}
                  />
                </div>
              </TextField>
            </div>

            <div class="w-full lg:w-56">
              <Select<string>
                options={areaOptions()}
                value={filters.values.area() || t('customers.allAreas')}
                onChange={(val) => {
                  const next = !val || val === t('customers.allAreas') ? '' : val;
                  filters.setters.area(next);
                }}
                itemComponent={(props) => (
                  <SelectItem item={props.item}>{props.item.rawValue}</SelectItem>
                )}
              >
                <SelectTrigger class="h-10 w-full" aria-label={t('customers.areaFilter')}>
                  <SelectValue<string>>
                    {(state) => state.selectedOption() || t('customers.areaFilter')}
                  </SelectValue>
                </SelectTrigger>
                <SelectContent />
              </Select>
            </div>

            <div class="flex items-center justify-between sm:justify-end gap-2 sm:col-span-2 lg:col-auto">
              <div class="inline-flex items-center rounded-md border bg-background p-0.5" role="group" aria-label={t('customers.viewModeLabel')}>
                <Button
                  type="button"
                  variant={viewMode() === 'card' ? 'default' : 'ghost'}
                  size="sm"
                  class="h-8 px-2.5 gap-1.5 text-xs"
                  aria-pressed={viewMode() === 'card'}
                  onClick={() => handleSetViewMode('card')}
                >
                  <IconLayoutGrid class="size-3.5" />
                  <span class="hidden sm:inline">{t('customers.cardView')}</span>
                </Button>
                <Button
                  type="button"
                  variant={viewMode() === 'list' ? 'default' : 'ghost'}
                  size="sm"
                  class="h-8 px-2.5 gap-1.5 text-xs"
                  aria-pressed={viewMode() === 'list'}
                  onClick={() => handleSetViewMode('list')}
                >
                  <IconLayoutList class="size-3.5" />
                  <span class="hidden sm:inline">{t('customers.listView')}</span>
                </Button>
              </div>
            </div>
          </div>

          <Show when={auth.can('shipping:print') && selectedCustomers().size > 0}>
            <div class="mt-3 pt-3 border-t flex flex-wrap items-center justify-between gap-2">
              <span class="text-xs font-medium text-muted-foreground">
                {t('customers.selectedCount', { count: selectedCustomers().size })}
              </span>
              <div class="flex items-center gap-2">
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  class="h-8 text-xs"
                  onClick={() => setSelectedCustomers(new Set<string>())}
                >
                  {t('customers.clearSelection')}
                </Button>
                <Button
                  type="button"
                  size="sm"
                  class="h-8 text-xs gap-1.5"
                  onClick={handlePrintSelected}
                >
                  <IconPrinter class="size-3.5" />
                  <span>{t('customers.printSelected', { count: selectedCustomers().size })}</span>
                </Button>
              </div>
            </div>
          </Show>
        </CardContent>
      </Card>

      {/* Initial load error */}
      <Show when={initialError()}>
        <Alert variant="destructive">
          <IconAlertCircle class="size-4" />
          <AlertTitle>{t('common.error')}</AlertTitle>
          <AlertDescription class="flex items-center justify-between">
            <span>{initialError()}</span>
            <Button
              variant="outline"
              size="sm"
              class="h-8"
              onClick={() => fetchInitial(filters.debouncedValues.search(), filters.values.area())}
            >
              {t('common.retry')}
            </Button>
          </AlertDescription>
        </Alert>
      </Show>

      {/* Customer Cards Grid */}
      <Show
        when={!isLoadingInitial()}
        fallback={
          <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            <For each={[1, 2, 3, 4, 5, 6]}>
              {() => (
                <Card>
                  <CardHeader class="space-y-2">
                    <Skeleton class="h-6 w-3/4" />
                    <Skeleton class="h-4 w-1/2" />
                  </CardHeader>
                  <CardContent class="space-y-2">
                    <Skeleton class="h-4 w-full" />
                    <Skeleton class="h-4 w-full" />
                  </CardContent>
                </Card>
              )}
            </For>
          </div>
        }
      >
        <Show
          when={customers().length > 0}
          fallback={
            <Card>
              <CardContent class="p-12 text-center text-muted-foreground">
                {filters.debouncedValues.search() ? (
                  <p>
                    {t('customers.noCustomersMatch', { query: filters.debouncedValues.search() })}
                  </p>
                ) : (
                  <p>{t('customers.noCustomersRecorded')}</p>
                )}
              </CardContent>
            </Card>
          }
        >
          <Show
            when={viewMode() === 'card'}
            fallback={
              <DataTable>
                <TableHeader>
                  <TableRow>
                    <Show when={auth.can('shipping:print')}>
                      <TableHead class="w-10">
                        <input
                          type="checkbox"
                          aria-label={t('customers.selectAll')}
                          checked={allLoadedSelected()}
                          onChange={(e) => toggleAllLoaded(e.currentTarget.checked)}
                          class="size-4 rounded border-input cursor-pointer"
                        />
                      </TableHead>
                    </Show>
                    <SortableTableHead
                      field="name"
                      label={t('customers.colName')}
                      direction={sortState().field === 'name' ? sortState().direction : undefined}
                      onSort={(f) => setSortState((prev) => nextSortState(prev, f))}
                    />
                    <SortableTableHead
                      field="area"
                      label={t('customers.colArea')}
                      direction={sortState().field === 'area' ? sortState().direction : undefined}
                      onSort={(f) => setSortState((prev) => nextSortState(prev, f))}
                    />
                    <TableHead>{t('customers.colAddress')}</TableHead>
                    <SortableTableHead
                      field="recipient_name"
                      label={t('customers.colRecipient')}
                      direction={sortState().field === 'recipient_name' ? sortState().direction : undefined}
                      onSort={(f) => setSortState((prev) => nextSortState(prev, f))}
                    />
                    <TableHead>{t('customers.colPhone')}</TableHead>
                    <SortableTableHead
                      field="total_orders"
                      label={t('customers.colOrders')}
                      direction={sortState().field === 'total_orders' ? sortState().direction : undefined}
                      onSort={(f) => setSortState((prev) => nextSortState(prev, f))}
                      class="text-right"
                    />
                    <SortableTableHead
                      field="last_order_date"
                      label={t('customers.colLastOrder')}
                      direction={sortState().field === 'last_order_date' ? sortState().direction : undefined}
                      onSort={(f) => setSortState((prev) => nextSortState(prev, f))}
                    />
                    <TableHead class="text-right">{t('common.action')}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  <For each={sortedCustomers()}>
                    {(cust) => {
                      const isChecked = () => selectedCustomers().has(cust.name);
                      return (
                        <TableRow data-state={isChecked() ? 'selected' : undefined}>
                          <Show when={auth.can('shipping:print')}>
                            <TableCell>
                              <input
                                type="checkbox"
                                aria-label={cust.name}
                                checked={isChecked()}
                                onChange={() => toggleCustomerSelection(cust.name)}
                                class="size-4 rounded border-input cursor-pointer"
                              />
                            </TableCell>
                          </Show>
                          <TableCell class="font-medium max-w-[220px]">
                            <A
                              href={customerDetailPath(cust.name)}
                              class="hover:underline text-foreground font-semibold block truncate"
                            >
                              {cust.name}
                            </A>
                          </TableCell>
                          <TableCell class="text-xs text-muted-foreground whitespace-nowrap">
                            {cust.area || t('customers.unknownArea')}
                          </TableCell>
                          <TableCell class="text-xs text-muted-foreground max-w-[220px]">
                            <span class="block truncate" title={cust.address || ''}>
                              {cust.address || '-'}
                            </span>
                          </TableCell>
                          <TableCell class="text-xs whitespace-nowrap">
                            {cust.recipient_name || '-'}
                          </TableCell>
                          <TableCell class="text-xs font-mono whitespace-nowrap">
                            {cust.recipient_phone || '-'}
                          </TableCell>
                          <TableCell class="text-right text-xs font-medium tabular-nums">
                            {cust.total_orders}
                          </TableCell>
                          <TableCell class="text-xs whitespace-nowrap">
                            {cust.last_order_date ? formatDate(cust.last_order_date) : '-'}
                          </TableCell>
                          <TableCell class="text-right">
                            <div class="inline-flex items-center justify-end gap-1">
                              <Button
                                as={A}
                                href={customerDetailPath(cust.name)}
                                variant="ghost"
                                size="icon"
                                class="size-8"
                                title={t('customers.viewDetail')}
                                aria-label={t('customers.viewDetail')}
                              >
                                <IconEye class="size-4" />
                              </Button>
                              <Show when={auth.can('alias:write')}>
                                <Button
                                  type="button"
                                  variant="ghost"
                                  size="icon"
                                  class="size-8"
                                  title={t('customers.editAlias')}
                                  aria-label={t('customers.editAlias')}
                                  onClick={() => openEditModal(cust)}
                                >
                                  <IconEdit class="size-4" />
                                </Button>
                              </Show>
                              <Show when={auth.can('shipping:print')}>
                                <Button
                                  as={A}
                                  href={shippingLabelsAddPath(cust.name)}
                                  variant="ghost"
                                  size="icon"
                                  class="size-8"
                                  title={t('customers.printLabel')}
                                  aria-label={t('customers.printLabel')}
                                >
                                  <IconPrinter class="size-4" />
                                </Button>
                              </Show>
                            </div>
                          </TableCell>
                        </TableRow>
                      );
                    }}
                  </For>
                </TableBody>
              </DataTable>
            }
          >
            <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
              <For each={customers()}>
                {(cust) => {
                  const selesaiCount =
                    (cust.status_counts?.SELESAI || 0) + (cust.status_counts?.COMPLETED || 0);
                  const totalItems = cust.total_items || 1;
                  const fulfillmentPct = Math.min(100, Math.round((selesaiCount / totalItems) * 100));

                  return (
                    <Card class="flex flex-col justify-between transition-shadow hover:shadow-md min-w-0">
                      <div class="min-w-0">
                        <CardHeader class="pb-3">
                          <div class="flex items-start justify-between gap-2 min-w-0">
                            <div class="space-y-1 min-w-0 flex-1">
                              <CardTitle class="text-base font-semibold leading-tight flex items-center gap-1.5 min-w-0">
                                <IconBuildingHospital class="size-4 text-primary shrink-0" />
                                <A href={customerDetailPath(cust.name)} class="truncate hover:underline">
                                  {cust.name}
                                </A>
                              </CardTitle>
                              <p class="text-xs text-muted-foreground truncate">{cust.area || t('customers.unknownArea')}</p>
                            </div>
                            <Badge status={t('customers.orders', { count: cust.total_orders })} pill class="shrink-0" />
                          </div>
                        </CardHeader>

                        <CardContent class="space-y-3 pb-3">
                          <div class="rounded-md bg-muted/40 p-2.5 space-y-1.5 text-xs">
                            <div class="flex justify-between">
                              <span class="text-muted-foreground">{t('customers.totalLineItems')}</span>
                              <span class="font-medium text-foreground">{cust.total_items.toLocaleString()}</span>
                            </div>
                            <div class="flex justify-between">
                              <span class="text-muted-foreground">{t('customers.latestOrder')}</span>
                              <span class="font-medium text-foreground">{cust.last_order_date || '-'}</span>
                            </div>
                          </div>

                          <Show when={cust.latitude != null && cust.longitude != null}>
                            <div class="inline-flex items-center gap-1 rounded-md bg-primary/10 text-primary px-2 py-0.5 text-[11px] font-mono">
                              <IconMapPin class="size-3 shrink-0" />
                              <span>
                                {cust.latitude!.toFixed(4)}, {cust.longitude!.toFixed(4)}
                              </span>
                            </div>
                          </Show>

                          <div class="space-y-1">
                            <div class="flex justify-between text-xs">
                              <span class="text-muted-foreground">{t('customers.fulfillmentRate')}</span>
                              <span class="font-semibold">{fulfillmentPct}%</span>
                            </div>
                            <div class="h-2 w-full overflow-hidden rounded-full bg-secondary">
                              <div
                                class="h-full bg-primary transition-all duration-300"
                                style={{ width: `${fulfillmentPct}%` }}
                              />
                            </div>
                          </div>
                        </CardContent>
                      </div>

                      <div>
                        <Separator class="my-2" />
                        <CardFooter class="pt-2 flex gap-2">
                          <Show when={auth.can('alias:write')}>
                          <Button
                            variant="outline"
                            size="sm"
                            class="flex-1 gap-1.5 text-xs h-8"
                            onClick={() => openEditModal(cust)}
                          >
                            <IconEdit class="size-3.5" />
                            <span>{t('customers.editAlias')}</span>
                          </Button>
                          </Show>
                          <Show when={auth.can('shipping:print')}>
                            <Button
                              as={A}
                              href={shippingLabelsAddPath(cust.name)}
                              variant="outline"
                              size="icon"
                              class="size-8 shrink-0"
                              title={t('customers.printLabel')}
                              aria-label={t('customers.printLabel')}
                            >
                              <IconPrinter class="size-3.5" />
                            </Button>
                          </Show>
                          <Show when={canAccessRoute(auth, ROUTES.orders)}>
                          <Button
                            as={A}
                            href={`/orders?customer=${encodeURIComponent(cust.name)}`}
                            variant="ghost"
                            size="sm"
                            class="flex-1 gap-1 text-xs h-8 text-primary"
                          >
                            <span>{t('common.orders')}</span>
                            <IconArrowRight class="size-3.5" />
                          </Button>
                          </Show>
                        </CardFooter>
                      </div>
                    </Card>
                  );
                }}
              </For>
            </div>
          </Show>

          {/* Sentinel for infinite scroll */}
          <div ref={(el) => setSentinelRef(el)} class="py-6 text-center text-sm text-muted-foreground">
            <Show when={isLoadingMore()}>
              <div class="inline-flex items-center justify-center gap-2">
                <IconLoader2 class="size-4 animate-spin text-primary" />
                <span>
                  {t('customers.loadingMore', { count: customers().length, total: total() ?? 0 })}
                </span>
              </div>
            </Show>

            <Show when={!isLoadingMore() && (total() ?? 0) > customers().length}>
              <div class="text-xs text-muted-foreground">
                {t('customers.showingCount', { count: customers().length, total: total() ?? 0, remaining: Math.max(0, (total() ?? 0) - customers().length) })}
              </div>
            </Show>

            <Show when={!isLoadingMore() && (total() ?? 0) <= customers().length}>
              <div class="text-xs text-muted-foreground font-medium">
                {t('customers.allLoaded', { total: total() ?? 0 })}
              </div>
            </Show>

            <Show when={loadError()}>
              <div class="mt-2 text-sm text-destructive flex items-center justify-center gap-2">
                <span>{loadError()}</span>
                <Button variant="outline" size="sm" class="h-7 text-xs" onClick={() => loadMore()}>
                  {t('common.retry')}
                </Button>
              </div>
            </Show>
          </div>
        </Show>
      </Show>

      {/* Solid-UI Dialog for Edit Customer Alias */}
      <Dialog open={modalOpen()} onOpenChange={setModalOpen}>
        <DialogContent class="sm:max-w-lg">
          <form onSubmit={handleSaveAlias} class="space-y-4">
            <DialogHeader>
              <DialogTitle>{t('customers.editAliasTitle')}</DialogTitle>
              <DialogDescription>
                {t('customers.editAliasDesc')}
              </DialogDescription>
            </DialogHeader>

            <Show when={errorMessage()}>
              <Alert variant="destructive">
                <IconAlertCircle class="size-4" />
                <AlertTitle>{t('common.validationError')}</AlertTitle>
                <AlertDescription>{errorMessage()}</AlertDescription>
              </Alert>
            </Show>

            <div class="space-y-3">
              <TextField value={aliasSpelling()} onChange={setAliasSpelling} class="w-full">
                <TextFieldLabel class="text-xs font-semibold">{t('customers.aliasSpelling')}</TextFieldLabel>
                <TextFieldInput placeholder={t('customers.sourceSpellingPlaceholder')} class="h-9 w-full" />
              </TextField>

              <div class="space-y-1 flex flex-col w-full">
                <label class="text-xs font-semibold">{t('customers.canonicalGroup')}</label>
                <Select<string>
                  options={canonicalOptions()}
                  value={
                    selectedCanonical() === '__NEW__'
                      ? t('customers.newCanonicalOption')
                      : selectedCanonical() || canonicalOptions()[0]
                  }
                  onChange={(val) => {
                    if (val === t('customers.newCanonicalOption')) {
                      setSelectedCanonical('__NEW__');
                      if (!newCanonicalName()) setNewCanonicalName(aliasSpelling());
                    } else {
                      setSelectedCanonical(val || '');
                    }
                  }}
                  itemComponent={(props) => (
                    <SelectItem item={props.item}>{props.item.rawValue}</SelectItem>
                  )}
                >
                  <SelectTrigger class="h-9 w-full">
                    <SelectValue<string>>
                      {(state) => state.selectedOption() || t('customers.selectCanonical')}
                    </SelectValue>
                  </SelectTrigger>
                  <SelectContent />
                </Select>
              </div>

              <Show when={selectedCanonical() === '__NEW__'}>
                <TextField
                  value={newCanonicalName()}
                  onChange={setNewCanonicalName}
                  class="w-full"
                >
                  <TextFieldLabel class="text-xs font-semibold">{t('customers.newCanonicalName')}</TextFieldLabel>
                  <TextFieldInput placeholder={t('customers.officialCustomerPlaceholder')} class="h-9 w-full" />
                </TextField>
              </Show>

              <div class="space-y-1 flex flex-col w-full">
                <label class="text-xs font-semibold">{t('customers.deliveryArea')}</label>
                <AreaCombobox
                  value={aliasArea()}
                  onChange={setAliasArea}
                  areas={() => auth.can('area:read') ? areasData()?.areas : undefined}
                  placeholder={t('customers.areaPlaceholder')}
                  class="w-full"
                />
              </div>

              <Show when={auth.can('alias:write')}>
                <CustomerLocationPicker
                  latitude={locationLat()}
                  longitude={locationLng()}
                  onLatitudeChange={setLocationLat}
                  onLongitudeChange={setLocationLng}
                  area={aliasArea()}
                  disabled={isSubmitting() || !auth.can('alias:write')}
                />
              </Show>
            </div>

            <DialogFooter class="pt-2">
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => setModalOpen(false)}
                disabled={isSubmitting()}
              >
                {t('common.cancel')}
              </Button>
              <Button type="submit" size="sm" disabled={isSubmitting() || !auth.can('alias:write')}>
                <Show when={isSubmitting()} fallback={t('customers.saveAlias')}>
                  <span class="flex items-center gap-1.5">
                    <IconLoader2 class="size-3.5 animate-spin" /> {t('common.saving')}
                  </span>
                </Show>
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  );
};
