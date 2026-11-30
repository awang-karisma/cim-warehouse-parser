import { type Component, createSignal, Show, For } from 'solid-js';
import { A, useNavigate } from '@solidjs/router';
import {
  IconChevronRight,
  IconChevronDown,
  IconLoader2,
} from '@tabler/icons-solidjs';
import { useI18n } from '~/i18n';
import { orderDetailPath } from '~/routes';
import type { Order } from '~/types';
import { getDominantOrderStatus } from '~/utils/orderStatus';
import {
  Table,
  TableHeader,
  TableBody,
  TableHead,
  TableRow,
  TableCell,
} from '~/components/ui/table';
import { DataTable } from '~/components/DataTable';
import { Button } from '~/components/ui/button';
import { Badge } from '~/components/Badge';
import { TableSkeleton } from '~/components/TableSkeleton';
import { DataTablePagination } from '~/components/data-table-pagination';
import { SortableTableHead } from '~/components/SortableTableHead';
import { ItemProgress } from '~/components/ItemProgress';
import { Tooltip, TooltipTrigger, TooltipContent } from '~/components/ui/tooltip';
import { DeliveryDateBadges } from '~/components/DeliveryDateBadges';

export interface OrdersTableProps {
  orders: Order[] | undefined;
  total: number;
  loading: boolean;
  limit: number;
  offset: number;
  sortField: string;
  sortOrder: 'asc' | 'desc';
  onSort: (field: string) => void;
  onPageChange: (nextOffset: number) => void;
  onLimitChange: (nextLimit: number) => void;
}

export const OrdersTable: Component<OrdersTableProps> = (props) => {
  const { t } = useI18n();
  const navigate = useNavigate();
  const [expandedOrders, setExpandedOrders] = createSignal<Record<string, boolean>>({});

  const toggleExpand = (orderId: string) => {
    setExpandedOrders((prev) => ({
      ...prev,
      [orderId]: !prev[orderId],
    }));
  };

  return (
    <div class="space-y-4">
      <DataTable>
        <TableHeader>
          <TableRow>
            <TableHead class="w-10 px-2 text-center">
              <span class="sr-only">{t('orders.expand')}</span>
            </TableHead>
            <SortableTableHead
              field="date"
              label={t('orders.date')}
              direction={props.sortField === 'date' ? props.sortOrder : undefined}
              onSort={props.onSort}
            />
            <SortableTableHead
              field="customer"
              label={t('orders.customer')}
              direction={props.sortField === 'customer' ? props.sortOrder : undefined}
              onSort={props.onSort}
            />
            <SortableTableHead
              field="area"
              label={t('orders.area')}
              direction={props.sortField === 'area' ? props.sortOrder : undefined}
              onSort={props.onSort}
            />
            <SortableTableHead
              field="items"
              label={t('orders.itemsCount')}
              class="text-right"
              direction={props.sortField === 'items' ? props.sortOrder : undefined}
              onSort={props.onSort}
            />
            <SortableTableHead
              field="status"
              label={t('orders.status')}
              direction={props.sortField === 'status' ? props.sortOrder : undefined}
              onSort={props.onSort}
            />
            <TableHead class="text-right">{t('orders.action')}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <Show
            when={!props.loading}
            fallback={
              <>
                <TableRow>
                  <TableCell colspan={7} class="py-6 text-center">
                    <div class="flex items-center justify-center gap-2 text-sm text-muted-foreground">
                      <IconLoader2 class="size-4 animate-spin text-primary" />
                      <span>{t('orders.loadingOrders')}</span>
                    </div>
                  </TableCell>
                </TableRow>
                <TableSkeleton columns={7} rows={5} />
              </>
            }
          >
            <Show
              when={props.orders && props.orders.length > 0}
              fallback={
                <TableRow>
                  <TableCell colspan={7} class="h-24 text-center text-muted-foreground">
                    {t('orders.noOrdersFound')}
                  </TableCell>
                </TableRow>
              }
            >
              <For each={props.orders}>
                {(order) => {
                  const isExpanded = () => !!expandedOrders()[order.id];
                  const firstStatus = getDominantOrderStatus(order.items);
                  return (
                    <>
                      <TableRow
                        class={`cursor-pointer transition-colors ${
                          isExpanded() ? 'bg-muted/30 border-b-0' : 'hover:bg-muted/50'
                        }`}
                        onClick={() => toggleExpand(order.id)}
                      >
                        <TableCell class="w-10 px-2 text-center">
                          <button
                            type="button"
                            class="p-1 rounded hover:bg-muted text-muted-foreground transition-colors inline-flex items-center justify-center cursor-pointer"
                            aria-label={
                              isExpanded()
                                ? t('orders.collapseOrder', { id: order.id })
                                : t('orders.expandOrder', { id: order.id })
                            }
                            aria-expanded={isExpanded()}
                            onClick={(e) => {
                              e.stopPropagation();
                              toggleExpand(order.id);
                            }}
                          >
                            <Show when={isExpanded()} fallback={<IconChevronRight class="size-4" />}>
                              <IconChevronDown class="size-4 text-primary" />
                            </Show>
                          </button>
                        </TableCell>
                        <TableCell class="text-xs text-muted-foreground">{order.tanggal}</TableCell>
                        <TableCell class="font-medium">{order.customer}</TableCell>
                        <TableCell class="text-xs text-muted-foreground">{order.area}</TableCell>
                        <TableCell class="text-right font-medium">
                          {order.total_items || order.items?.length || 0}
                        </TableCell>
                        <TableCell>
                          <Badge status={firstStatus} kind="order" />
                        </TableCell>
                        <TableCell class="text-right" onClick={(e) => e.stopPropagation()}>
                          <Button
                            as={A}
                            href={orderDetailPath(order.id)}
                            variant="ghost"
                            size="sm"
                            class="text-xs"
                          >
                            {t('orders.viewDetail')}
                          </Button>
                        </TableCell>
                      </TableRow>

                      {/* Detail Tray for Line Items */}
                      <Show when={isExpanded()}>
                        <TableRow class="bg-muted/15 border-b border-border/80">
                          <TableCell colspan={7} class="p-4">
                            <div class="rounded-lg border border-border bg-background overflow-hidden shadow-xs">
                              <div class="overflow-x-auto">
                                <Table class="text-xs">
                                  <TableHeader class="bg-muted/20">
                                    <TableRow>
                                      <TableHead class="w-12 h-9 px-3 text-muted-foreground font-semibold">#</TableHead>
                                      <TableHead class="h-9 px-3 text-muted-foreground font-semibold">
                                        {t('orders.itemName')}
                                      </TableHead>
                                      <TableHead class="h-9 px-3 text-muted-foreground font-semibold min-w-[140px]">
                                        {t('orders.progress')}
                                      </TableHead>
                                      <TableHead class="h-9 px-3 text-muted-foreground font-semibold">
                                        {t('orderDetail.leadTime')}
                                      </TableHead>
                                      <TableHead class="h-9 px-3 text-muted-foreground font-semibold">
                                        {t('orders.statusOrder')}
                                      </TableHead>
                                      <TableHead class="h-9 px-3 text-muted-foreground font-semibold">
                                        {t('orders.statusBarang')}
                                      </TableHead>
                                    </TableRow>
                                  </TableHeader>
                                  <TableBody>
                                    <Show
                                      when={order.items && order.items.length > 0}
                                      fallback={
                                        <TableRow>
                                          <TableCell colspan={6} class="h-16 text-center text-xs text-muted-foreground">
                                            {t('orders.noLineItemsFound')}
                                          </TableCell>
                                        </TableRow>
                                      }
                                    >
                                      <For each={order.items}>
                                        {(item, idx) => (
                                          <TableRow
                                            class="hover:bg-muted/30 cursor-pointer transition-colors focus-visible:outline-none focus-visible:bg-muted/40 focus-visible:ring-1 focus-visible:ring-ring"
                                            tabIndex={0}
                                            role="link"
                                            aria-label={t('orders.viewItemDetailAria', {
                                              id: order.id,
                                              item: item.nama_barang,
                                            })}
                                            onClick={() => navigate(orderDetailPath(order.id))}
                                            onKeyDown={(e) => {
                                              if (e.key === 'Enter' || e.key === ' ') {
                                                e.preventDefault();
                                                navigate(orderDetailPath(order.id));
                                              }
                                            }}
                                          >
                                            <TableCell class="py-2.5 px-3 font-mono text-muted-foreground">
                                              {item.row_index || idx() + 1}
                                            </TableCell>
                                            <TableCell class="py-2.5 px-3 font-medium text-foreground">
                                              {item.nama_barang}
                                            </TableCell>
                                            <TableCell class="py-2.5 px-3">
                                              <div class="flex flex-col gap-1 min-w-[130px] max-w-[200px]">
                                                <ItemProgress
                                                  terkirim={item.jumlah_terkirim}
                                                  total={item.jumlah}
                                                />
                                                <span class="text-[11px] font-mono text-muted-foreground">
                                                  {item.jumlah_terkirim || '0'} / {item.jumlah || '0'}
                                                  {item.satuan ? ` ${item.satuan}` : ''}
                                                </span>
                                              </div>
                                            </TableCell>
                                            <TableCell class="py-2.5 px-3">
                                              {(() => {
                                                const hasLeadTime = Boolean(
                                                  item.lead_time_pengiriman &&
                                                    item.lead_time_pengiriman.trim() !== '' &&
                                                    item.lead_time_pengiriman.trim() !== '-'
                                                );
                                                const hasDeliveryDate = Boolean(
                                                  item.tanggal_pengiriman &&
                                                    item.tanggal_pengiriman.trim() !== '' &&
                                                    item.tanggal_pengiriman.trim() !== '-'
                                                );
                                                if (hasDeliveryDate) {
                                                  return (
                                                    <Tooltip>
                                                      <TooltipTrigger
                                                        as="span"
                                                        tabIndex={0}
                                                        onClick={(e: MouseEvent) => e.stopPropagation()}
                                                        class="inline-flex items-center font-mono text-xs tabular-nums underline decoration-dotted underline-offset-4 cursor-help focus:outline-none focus-visible:ring-1 focus-visible:ring-ring rounded-xs"
                                                      >
                                                        {hasLeadTime ? `${item.lead_time_pengiriman}d` : '-'}
                                                      </TooltipTrigger>
                                                      <TooltipContent class="max-w-xs p-2">
                                                        <DeliveryDateBadges date={item.tanggal_pengiriman} />
                                                      </TooltipContent>
                                                    </Tooltip>
                                                  );
                                                }
                                                if (hasLeadTime) {
                                                  return (
                                                    <span class="font-mono text-xs tabular-nums">
                                                      {item.lead_time_pengiriman}d
                                                    </span>
                                                  );
                                                }
                                                return <span class="text-xs text-muted-foreground">-</span>;
                                              })()}
                                            </TableCell>
                                            <TableCell class="py-2.5 px-3">
                                              <Badge status={item.status_order} kind="order" />
                                            </TableCell>
                                            <TableCell class="py-2.5 px-3">
                                              <Badge status={item.status_barang} kind="item" />
                                            </TableCell>
                                          </TableRow>
                                        )}
                                      </For>
                                    </Show>
                                  </TableBody>
                                </Table>
                              </div>
                            </div>
                          </TableCell>
                        </TableRow>
                      </Show>
                    </>
                  );
                }}
              </For>
            </Show>
          </Show>
        </TableBody>
      </DataTable>

      <Show when={props.total > 0}>
        <DataTablePagination
          total={props.total}
          limit={props.limit}
          offset={props.offset}
          onPageChange={props.onPageChange}
          onLimitChange={props.onLimitChange}
        />
      </Show>
    </div>
  );
};
