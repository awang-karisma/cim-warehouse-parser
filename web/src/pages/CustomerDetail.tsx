import { type Component, createResource, createSignal, createEffect, createMemo, Show, For } from 'solid-js';
import { A, useParams, useNavigate } from '@solidjs/router';
import {
  IconArrowLeft,
  IconBuildingHospital,
  IconMapPin,
  IconAddressBook,
  IconClipboardList,
  IconPrinter,
  IconCheck,
  IconAlertCircle,
  IconLoader2,
  IconArrowRight,
  IconExternalLink,
} from '@tabler/icons-solidjs';
import { useI18n } from '~/i18n';
import { useAuth } from '~/auth';
import { ROUTES, canAccessRoute, shippingLabelsAddPath } from '~/routes';
import { getCustomerByName, getCustomerAliases, getOrders, setCustomerLocation } from '~/api';
import { CustomerLocationPicker, parseCoordinatePair } from '~/components/CustomerLocationPicker';
import { OrdersTable } from '~/components/OrdersTable';
import { Card, CardHeader, CardTitle, CardDescription, CardContent } from '~/components/ui/card';
import { TextField, TextFieldInput, TextFieldLabel, TextFieldTextArea } from '~/components/ui/text-field';
import { Button } from '~/components/ui/button';
import { Alert, AlertTitle, AlertDescription } from '~/components/ui/alert';
import { Skeleton } from '~/components/ui/skeleton';
export const CustomerDetail: Component = () => {
  const { t, formatDate } = useI18n();
  const auth = useAuth();
  const params = useParams<{ name: string }>();
  const navigate = useNavigate();

  const customerName = createMemo(() => {
    try {
      return decodeURIComponent(params.name || '').trim();
    } catch {
      return (params.name || '').trim();
    }
  });

  const [customer, { refetch: refetchCustomer }] = createResource(
    customerName,
    (name) => (name ? getCustomerByName(name) : undefined)
  );
  const [aliasesData] = createResource(
    () => auth.can('alias:read'),
    (allowed) => (allowed ? getCustomerAliases() : undefined)
  );
  const [ordersSortField, setOrdersSortField] = createSignal('date');
  const [ordersSortOrder, setOrdersSortOrder] = createSignal<'asc' | 'desc'>('desc');
  const [ordersLimit, setOrdersLimit] = createSignal(10);
  const [ordersOffset, setOrdersOffset] = createSignal(0);

  const ordersQueryParams = createMemo(() => {
    const name = customerName();
    if (!auth.can('order:read') || !name) return null;
    return {
      customer: name,
      sort: ordersSortField(),
      order: ordersSortOrder(),
      limit: ordersLimit(),
      offset: ordersOffset(),
    };
  });
  const [ordersData] = createResource(ordersQueryParams, (q) => (q ? getOrders(q) : undefined));

  const handleOrdersSort = (field: string) => {
    if (ordersSortField() === field) {
      setOrdersSortOrder((prev) => (prev === 'asc' ? 'desc' : 'asc'));
    } else {
      setOrdersSortField(field);
      setOrdersSortOrder('asc');
    }
    setOrdersOffset(0);
  };

  const handleOrdersLimitChange = (newLimit: number) => {
    setOrdersLimit(newLimit);
    setOrdersOffset(0);
  };
  // Contact form state
  const [address, setAddress] = createSignal('');
  const [recipientName, setRecipientName] = createSignal('');
  const [recipientPhone, setRecipientPhone] = createSignal('');
  const [savingContact, setSavingContact] = createSignal(false);
  const [contactSavedMsg, setContactSavedMsg] = createSignal<string | null>(null);
  const [contactError, setContactError] = createSignal<string | null>(null);

  // Coordinates form state
  const [locLat, setLocLat] = createSignal('');
  const [locLng, setLocLng] = createSignal('');
  const [savingLoc, setSavingLoc] = createSignal(false);
  const [locSavedMsg, setLocSavedMsg] = createSignal<string | null>(null);
  const [locError, setLocError] = createSignal<string | null>(null);

  let hydratedFor = '';
  createEffect(() => {
    const c = customer();
    if (!c) return;
    if (hydratedFor !== c.name) {
      hydratedFor = c.name;
      setAddress(c.address || '');
      setRecipientName(c.recipient_name || '');
      setRecipientPhone(c.recipient_phone || '');
      setLocLat(c.latitude != null ? String(c.latitude) : '');
      setLocLng(c.longitude != null ? String(c.longitude) : '');
      setContactSavedMsg(null);
      setContactError(null);
      setLocSavedMsg(null);
      setLocError(null);
      setOrdersOffset(0);
    }
  });
  const matchingAliasGroup = createMemo(() => {
    const groups = aliasesData()?.groups || [];
    const target = (customer()?.name || customerName()).toLowerCase();
    return groups.find(
      (g) =>
        g.canonical.toLowerCase() === target ||
        g.aliases.some((a) => a.toLowerCase() === target)
    );
  });

  const handleSaveContact = async (e: Event) => {
    e.preventDefault();
    const c = customer();
    if (!c || !auth.can('alias:write') || savingContact()) return;
    setSavingContact(true);
    setContactSavedMsg(null);
    setContactError(null);
    try {
      await setCustomerLocation(c.name, c.latitude ?? null, c.longitude ?? null, {
        address: address().trim(),
        recipient_name: recipientName().trim(),
        recipient_phone: recipientPhone().trim(),
      });
      await refetchCustomer();
      setContactSavedMsg(t('customerDetail.contactSaved'));
    } catch (err: unknown) {
      setContactError(err instanceof Error ? err.message : t('customerDetail.contactSaveError'));
    } finally {
      setSavingContact(false);
    }
  };

  const handleSaveLocation = async (e: Event) => {
    e.preventDefault();
    const c = customer();
    if (!c || !auth.can('alias:write') || savingLoc()) return;
    setLocSavedMsg(null);
    setLocError(null);

    const coord = parseCoordinatePair(locLat(), locLng());
    if (!coord.valid) {
      setLocError(t(coord.errorKey || 'customers.coordRangeError'));
      return;
    }

    setSavingLoc(true);
    try {
      await setCustomerLocation(c.name, coord.lat, coord.lng);
      await refetchCustomer();
      setLocSavedMsg(t('customerDetail.locationSaved'));
    } catch (err: unknown) {
      setLocError(err instanceof Error ? err.message : t('customerDetail.locationSaveError'));
    } finally {
      setSavingLoc(false);
    }
  };

  return (
    <div class="flex flex-1 flex-col gap-6 min-w-0">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <Button
          type="button"
          variant="outline"
          size="sm"
          class="gap-1.5 text-xs h-9"
          onClick={() => navigate(ROUTES.customers)}
        >
          <IconArrowLeft class="size-4" />
          <span>{t('customerDetail.backToCustomers')}</span>
        </Button>

        <Show when={customer() && auth.can('shipping:print')}>
          <Button
            as={A}
            href={shippingLabelsAddPath(customer()!.name)}
            size="sm"
            class="gap-1.5 text-xs h-9"
          >
            <IconPrinter class="size-4" />
            <span>{t('customerDetail.printShippingLabel')}</span>
          </Button>
        </Show>
      </div>

      <Show
        when={!customer.loading}
        fallback={
          <div class="space-y-4">
            <Skeleton class="h-28 w-full" />
            <div class="grid gap-6 lg:grid-cols-2">
              <Skeleton class="h-64 w-full" />
              <Skeleton class="h-64 w-full" />
            </div>
          </div>
        }
      >
        <Show
          when={customer()}
          fallback={
            <Card>
              <CardContent class="p-12 text-center text-muted-foreground">
                <h3 class="text-lg font-bold text-foreground mb-2">{t('customerDetail.notFoundTitle')}</h3>
                <p class="text-sm text-muted-foreground mb-4">
                  {t('customerDetail.notFoundDesc', { name: customerName() })}
                </p>
                <Button as={A} href={ROUTES.customers} variant="outline" size="sm">
                  {t('customerDetail.backToCustomers')}
                </Button>
              </CardContent>
            </Card>
          }
        >
          {(c) => (
            <>
              {/* Customer Header Summary Card */}
              <Card>
                <CardHeader class="pb-4">
                  <div class="flex flex-col sm:flex-row sm:items-start sm:justify-between gap-4">
                    <div class="space-y-1.5 min-w-0">
                      <div class="flex items-center gap-2 min-w-0">
                        <IconBuildingHospital class="size-5 text-primary shrink-0" />
                        <h1 class="text-xl font-semibold tracking-tight truncate">{c().name}</h1>
                      </div>
                      <div class="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
                        <span>{c().area || t('customers.unknownArea')}</span>
                        <span>•</span>
                        <span>{t('customers.orders', { count: c().total_orders })}</span>
                        <span>•</span>
                        <span>{c().total_items.toLocaleString()} {t('common.itemsCount')}</span>
                        <Show when={c().last_order_date}>
                          <span>•</span>
                          <span>{t('customers.latestOrder')} {formatDate(c().last_order_date)}</span>
                        </Show>
                      </div>
                    </div>

                    <Show when={c().latitude != null && c().longitude != null}>
                      <div class="inline-flex items-center gap-1.5 rounded-md bg-primary/10 text-primary px-2.5 py-1 text-xs font-mono shrink-0 self-start">
                        <IconMapPin class="size-3.5 shrink-0" />
                        <span>
                          {c().latitude!.toFixed(5)}, {c().longitude!.toFixed(5)}
                        </span>
                      </div>
                    </Show>
                  </div>
                </CardHeader>
              </Card>

              <div class="grid gap-6 lg:grid-cols-2 items-start">
                {/* Left Column: Address & Contact + Alias Info */}
                <div class="flex flex-col gap-6 min-w-0">
                  <Card>
                    <CardHeader>
                      <CardTitle class="text-base font-semibold">{t('customerDetail.addressCardTitle')}</CardTitle>
                      <CardDescription>{t('customerDetail.addressCardDesc')}</CardDescription>
                    </CardHeader>
                    <CardContent>
                      <form onSubmit={handleSaveContact} class="space-y-4">
                        <Show when={contactError()}>
                          <Alert variant="destructive">
                            <IconAlertCircle class="size-4" />
                            <AlertTitle>{t('common.error')}</AlertTitle>
                            <AlertDescription>{contactError()}</AlertDescription>
                          </Alert>
                        </Show>
                        <Show when={contactSavedMsg()}>
                          <div class="flex items-center gap-2 rounded-md border border-status-selesai/30 bg-status-selesai/15 px-3 py-2 text-xs font-medium text-status-selesai">
                            <IconCheck class="size-4 shrink-0" />
                            <span>{contactSavedMsg()}</span>
                          </div>
                        </Show>

                        <TextField value={address()} onChange={setAddress} class="w-full" disabled={!auth.can('alias:write') || savingContact()}>
                          <TextFieldLabel class="text-xs font-semibold">{t('customerDetail.addressLabel')}</TextFieldLabel>
                          <TextFieldTextArea
                            rows={3}
                            placeholder={t('customerDetail.addressPlaceholder')}
                            class="w-full"
                          />
                        </TextField>

                        <div class="grid gap-4 sm:grid-cols-2">
                          <TextField value={recipientName()} onChange={setRecipientName} class="w-full" disabled={!auth.can('alias:write') || savingContact()}>
                            <TextFieldLabel class="text-xs font-semibold">{t('customerDetail.recipientNameLabel')}</TextFieldLabel>
                            <TextFieldInput
                              placeholder={t('customerDetail.recipientNamePlaceholder')}
                              class="h-10 w-full"
                            />
                          </TextField>

                          <TextField value={recipientPhone()} onChange={setRecipientPhone} class="w-full" disabled={!auth.can('alias:write') || savingContact()}>
                            <TextFieldLabel class="text-xs font-semibold">{t('customerDetail.recipientPhoneLabel')}</TextFieldLabel>
                            <TextFieldInput
                              placeholder={t('customerDetail.recipientPhonePlaceholder')}
                              class="h-10 w-full"
                            />
                          </TextField>
                        </div>

                        <Show when={auth.can('alias:write')}>
                          <div class="flex justify-end">
                            <Button type="submit" size="sm" disabled={savingContact()} class="gap-1.5">
                              <Show when={savingContact()} fallback={t('customerDetail.saveContactBtn')}>
                                <IconLoader2 class="size-3.5 animate-spin" />
                                <span>{t('common.saving')}</span>
                              </Show>
                            </Button>
                          </div>
                        </Show>
                      </form>
                    </CardContent>
                  </Card>

                  {/* Alias Group Card */}
                  <Show when={auth.can('alias:read')}>
                    <Card>
                      <CardHeader class="flex flex-row items-start justify-between gap-3 space-y-0">
                        <div>
                          <CardTitle class="text-base font-semibold flex items-center gap-2">
                            <IconAddressBook class="size-4 text-primary" />
                            <span>{t('customerDetail.aliasesCardTitle')}</span>
                          </CardTitle>
                          <CardDescription>{t('customerDetail.aliasesCardDesc')}</CardDescription>
                        </div>
                        <Show when={canAccessRoute(auth, ROUTES.customerAliases)}>
                          <Button as={A} href={ROUTES.customerAliases} variant="outline" size="sm" class="h-8 text-xs gap-1 shrink-0">
                            <span>{t('customerDetail.manageAliases')}</span>
                            <IconExternalLink class="size-3.5" />
                          </Button>
                        </Show>
                      </CardHeader>
                      <CardContent>
                        <Show
                          when={matchingAliasGroup()}
                          fallback={
                            <p class="text-xs text-muted-foreground">{t('customerDetail.noAliasesLinked')}</p>
                          }
                        >
                          {(grp) => (
                            <div class="space-y-2">
                              <div class="text-xs text-muted-foreground">
                                {t('customers.canonicalGroup')}:{' '}
                                <span class="font-semibold text-foreground">{grp().canonical}</span>
                              </div>
                              <div class="flex flex-wrap gap-1.5">
                                <For each={grp().aliases}>
                                  {(alias) => (
                                    <span class="inline-flex items-center rounded-md border bg-secondary px-2 py-0.5 text-xs font-medium">
                                      {alias}
                                    </span>
                                  )}
                                </For>
                              </div>
                            </div>
                          )}
                        </Show>
                      </CardContent>
                    </Card>
                  </Show>
                </div>

                {/* Right Column: Map Coordinates */}
                <Card class="min-w-0">
                  <CardHeader>
                    <CardTitle class="text-base font-semibold flex items-center gap-2">
                      <IconMapPin class="size-4 text-primary" />
                      <span>{t('customerDetail.locationCardTitle')}</span>
                    </CardTitle>
                    <CardDescription>{t('customerDetail.locationCardDesc')}</CardDescription>
                  </CardHeader>
                  <CardContent>
                    <form onSubmit={handleSaveLocation} class="space-y-4">
                      <Show when={locError()}>
                        <Alert variant="destructive">
                          <IconAlertCircle class="size-4" />
                          <AlertTitle>{t('common.validationError')}</AlertTitle>
                          <AlertDescription>{locError()}</AlertDescription>
                        </Alert>
                      </Show>
                      <Show when={locSavedMsg()}>
                        <div class="flex items-center gap-2 rounded-md border border-status-selesai/30 bg-status-selesai/15 px-3 py-2 text-xs font-medium text-status-selesai">
                          <IconCheck class="size-4 shrink-0" />
                          <span>{locSavedMsg()}</span>
                        </div>
                      </Show>

                      <CustomerLocationPicker
                        latitude={locLat()}
                        longitude={locLng()}
                        onLatitudeChange={setLocLat}
                        onLongitudeChange={setLocLng}
                        area={c().area}
                        disabled={!auth.can('alias:write') || savingLoc()}
                      />

                      <Show when={auth.can('alias:write')}>
                        <div class="flex justify-end">
                          <Button type="submit" size="sm" variant="outline" disabled={savingLoc()} class="gap-1.5">
                            <Show when={savingLoc()} fallback={t('customerDetail.saveLocationBtn')}>
                              <IconLoader2 class="size-3.5 animate-spin" />
                              <span>{t('common.saving')}</span>
                            </Show>
                          </Button>
                        </div>
                      </Show>
                    </form>
                  </CardContent>
                </Card>
              </div>

              {/* Order History Card */}
              <Show when={auth.can('order:read')}>
                <Card>
                  <CardHeader class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3 space-y-0">
                    <div>
                      <CardTitle class="text-base font-semibold flex items-center gap-2">
                        <IconClipboardList class="size-4 text-primary" />
                        <span>{t('customerDetail.orderHistoryTitle')}</span>
                      </CardTitle>
                      <CardDescription>{t('customerDetail.orderHistoryDesc')}</CardDescription>
                    </div>
                    <Button
                      as={A}
                      href={`${ROUTES.orders}?customer=${encodeURIComponent(c().name)}`}
                      variant="outline"
                      size="sm"
                      class="gap-1.5 text-xs h-8 self-start sm:self-auto"
                    >
                      <span>{t('common.viewAll')}</span>
                      <IconArrowRight class="size-3.5" />
                    </Button>
                  </CardHeader>
                  <CardContent>
                    <OrdersTable
                      orders={ordersData()?.orders}
                      total={ordersData()?.total ?? 0}
                      loading={ordersData.loading}
                      limit={ordersLimit()}
                      offset={ordersOffset()}
                      sortField={ordersSortField()}
                      sortOrder={ordersSortOrder()}
                      onSort={handleOrdersSort}
                      onPageChange={setOrdersOffset}
                      onLimitChange={handleOrdersLimitChange}
                    />
                  </CardContent>
                </Card>
              </Show>
            </>
          )}
        </Show>
      </Show>
    </div>
  );
};
