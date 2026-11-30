import { ORDER_STATUS } from '~/domain';

import { type Component, createResource, Show, createMemo } from 'solid-js';
import { useI18n } from '~/i18n';
import { useAuth } from '~/auth';
import { useSearchParams } from '@solidjs/router';
import { getOrders, getAreas } from '../api';
import { Card, CardContent } from '~/components/ui/card';
import {
  Select,
  SelectValue,
  SelectTrigger,
  SelectContent,
  SelectItem,
} from '~/components/ui/select';
import { TextField, TextFieldInput, TextFieldLabel } from '~/components/ui/text-field';
import { Button } from '~/components/ui/button';
import { OrdersTable } from '~/components/OrdersTable';
import { createUrlFilter } from '../utils/tableFilters';
const VALID_STATUSES = [ORDER_STATUS.UNFINISHED, ORDER_STATUS.COMPLETE, ORDER_STATUS.PROCESSING, ORDER_STATUS.PENDING, ORDER_STATUS.CANCELLED] as const;
const validRangeDate = (value: string | null): string => {
  if (!value || !/^\d{4}-\d{2}-\d{2}$/.test(value)) return '';
  const [year, month, day] = value.split('-').map(Number);
  const date = new Date(Date.UTC(year, month - 1, day));
  return date.getUTCFullYear() === year && date.getUTCMonth() === month - 1 && date.getUTCDate() === day ? value : '';
};


export const Orders: Component = () => {
  const { t } = useI18n();
  const [, setSearchParams] = useSearchParams();
  const filters = createUrlFilter({
    customer: {
      key: 'customer',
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
    tanggal: {
      key: 'tanggal',
      defaultValue: '',
      parse: (v) => v ?? '',
      serialize: (v) => v || null,
    },
    from: {
      key: 'from',
      defaultValue: '',
      parse: validRangeDate,
      serialize: (v) => v || null,
    },
    to: {
      key: 'to',
      defaultValue: '',
      parse: validRangeDate,
      serialize: (v) => v || null,
    },
    status: {
      key: 'status',
      defaultValue: '',
      parse: (v) => (v && VALID_STATUSES.includes(v as (typeof VALID_STATUSES)[number]) ? v : ''),
      serialize: (v) => v || null,
    },
    sort: {
      key: 'sort',
      defaultValue: 'date',
      parse: (v) => v ?? 'date',
      serialize: (v) => (v === 'date' ? null : v),
    },
    order: {
      key: 'order',
      defaultValue: 'desc' as 'asc' | 'desc',
      parse: (v) => (v === 'asc' ? 'asc' : 'desc'),
      serialize: (v) => (v === 'desc' ? null : v),
    },
    limit: {
      key: 'limit',
      defaultValue: 10,
      parse: (v) => {
        const n = parseInt(v ?? '10', 10);
        return isNaN(n) || n <= 0 ? 10 : n;
      },
      serialize: (v) => (v === 10 ? null : String(v)),
    },
    offset: {
      key: 'offset',
      defaultValue: 0,
      parse: (v) => {
        const n = parseInt(v ?? '0', 10);
        return isNaN(n) || n < 0 ? 0 : n;
      },
      serialize: (v) => (v === 0 ? null : String(v)),
    },
  });

  const auth = useAuth();
  const [areasData] = createResource(() => auth.can('area:read'), getAreas);

  const queryParams = createMemo(() => ({
    limit: filters.values.limit(),
    offset: filters.values.offset(),
    customer: filters.debouncedValues.customer() || undefined,
    area: filters.values.area() || undefined,
    tanggal: filters.values.tanggal() || undefined,
    status: filters.values.status() || undefined,
    from: filters.values.from() && filters.values.to() && filters.values.from() <= filters.values.to() ? filters.values.from() : undefined,
    to: filters.values.from() && filters.values.to() && filters.values.from() <= filters.values.to() ? filters.values.to() : undefined,
    sort: filters.values.sort(),
    order: filters.values.order(),
  }));

  const handleSort = (field: string) => {
    const currentSort = filters.values.sort();
    const currentOrder = filters.values.order();
    if (currentSort === field) {
      filters.setters.order(currentOrder === 'asc' ? 'desc' : 'asc');
    } else {
      filters.setters.sort(field);
      filters.setters.order('asc');
    }
  };

  const [data] = createResource(queryParams, (params) => getOrders(params));

  const applyFilters = (e?: Event) => {
    if (e) e.preventDefault();
    filters.flush();
  };

  const handleLimitChange = (newLimit: number) => {
    filters.setters.limit(newLimit);
    filters.setters.offset(0);
  };
  const areaOptions = createMemo(() => {
    const names = areasData()?.areas.map((a) => a.name) || [];
    const current = filters.values.area();
    if (current && !names.includes(current)) {
      return [t('orders.allAreas'), current, ...names];
    }
    return [t('orders.allAreas'), ...names];
  });

  const statusOptions = createMemo(() => [
    t('orders.allStatuses'),
		ORDER_STATUS.UNFINISHED,
		ORDER_STATUS.COMPLETE,
		ORDER_STATUS.PROCESSING,
		ORDER_STATUS.PENDING,
		ORDER_STATUS.CANCELLED,
  ]);

  return (
    <div class="flex flex-1 flex-col gap-6">
      {/* Filter Toolbar (Tasks Example Pattern) */}
      <Card>
        <CardContent class="p-4 md:p-6">
          <form class="grid grid-cols-1 sm:grid-cols-2 lg:flex lg:flex-wrap lg:items-end gap-4" onSubmit={applyFilters}>
            <div class="w-full lg:w-auto lg:flex-1 lg:min-w-[200px]">
              <TextField value={filters.values.customer()} onChange={filters.setters.customer}>
                <TextFieldLabel class="text-xs font-semibold text-muted-foreground">
                  {t('orders.customerName')}
                </TextFieldLabel>
                <TextFieldInput
                  placeholder={t('orders.filterPlaceholder')}
                  class="h-9 w-full"
                />
              </TextField>
            </div>

            <Show when={auth.can('area:read')}>
            <div class="w-full lg:w-auto lg:min-w-[180px] flex flex-col gap-1">
              <label class="text-xs font-semibold text-muted-foreground">{t('dashboard.area')}</label>
              <Select<string>
                options={areaOptions()}
                value={filters.values.area() || t('orders.allAreas')}
                onChange={(val) => filters.setters.area(!val || val === t('orders.allAreas') ? '' : val)}
                itemComponent={(props) => (
                  <SelectItem item={props.item}>{props.item.rawValue}</SelectItem>
                )}
              >
                <SelectTrigger class="h-9 w-full">
                  <SelectValue<string>>{(state) => state.selectedOption() || t('orders.allAreas')}</SelectValue>
                </SelectTrigger>
                <SelectContent />
              </Select>
            </div>
            </Show>
            <Show when={!auth.can('area:read') && filters.values.area()}>
              {(area) => (
                <Button type="button" variant="outline" size="sm" class="h-9" onClick={() => filters.setters.area('')}>
                  {t('dashboard.area')}: {area()} · {t('deliveryFlow.clearFilter')}
                </Button>
              )}
            </Show>

            <div class="w-full lg:w-auto lg:min-w-[150px]">
              <TextField value={filters.values.tanggal()} onChange={filters.setters.tanggal}>
                <TextFieldLabel class="text-xs font-semibold text-muted-foreground">
                  {t('orders.orderDate')}
                </TextFieldLabel>
                <TextFieldInput type="date" class="h-9 w-full" />
              </TextField>
            </div>

            <div class="w-full lg:w-auto lg:min-w-[150px] flex flex-col gap-1">
              <label class="text-xs font-semibold text-muted-foreground">{t('dashboard.status')}</label>
              <Select<string>
                options={statusOptions()}
                value={filters.values.status() || t('orders.allStatuses')}
                onChange={(val) => filters.setters.status(!val || val === t('orders.allStatuses') || val === 'All Statuses' || val === 'Semua Status' ? '' : val)}
                itemComponent={(props) => (
                  <SelectItem item={props.item}>{props.item.rawValue}</SelectItem>
                )}
              >
                <SelectTrigger class="h-9 w-full">
                  <SelectValue<string>>{(state) => state.selectedOption() || t('orders.allStatuses')}</SelectValue>
                </SelectTrigger>
                <SelectContent />
              </Select>
            </div>

            <div class="col-span-1 sm:col-span-2 lg:col-auto flex items-center gap-2 w-full lg:w-auto">
              <Button type="submit" size="sm" class="h-9 flex-1 sm:flex-initial">
                {t('common.apply')}
              </Button>
              <Button type="button" variant="outline" size="sm" class="h-9 flex-1 sm:flex-initial" onClick={filters.reset}>
                {t('common.reset')}
              </Button>
            </div>
          </form>
          <Show when={filters.values.from() && filters.values.to()}>
            <div class="mt-3 flex flex-wrap items-center gap-2 text-sm text-muted-foreground" role="status">
              <span>{t('orders.dateRangeActive', { from: filters.values.from(), to: filters.values.to() })}</span>
              <button type="button" class="font-medium text-foreground underline underline-offset-4 focus-visible:rounded-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring" onClick={() => setSearchParams({ from: undefined, to: undefined }, { replace: true })}>{t('orders.clearDateRange')}</button>
            </div>
          </Show>
        </CardContent>
      </Card>

      {/* Orders Table & Pagination Card */}
      <Card>
        <CardContent class="p-4 md:p-6">
          <OrdersTable
            orders={data()?.orders}
            total={data()?.total ?? 0}
            loading={data.loading}
            limit={filters.values.limit()}
            offset={filters.values.offset()}
            sortField={filters.values.sort()}
            sortOrder={filters.values.order()}
            onSort={handleSort}
            onPageChange={filters.setters.offset}
            onLimitChange={handleLimitChange}
          />
        </CardContent>
      </Card>
    </div>
  );
};
