/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { getCoreRowModel, useReactTable } from '@tanstack/react-table'
import { useTranslation } from 'react-i18next'

import { DataTablePagination, StaticDataTable } from '@/components/data-table'
import { Button } from '@/components/ui/button'
import { toIntlLocale } from '@/i18n/languages'
import { formatCNYFen } from '@/lib/currency'

import type { PurchasePage } from './api'

export function PurchaseList(props: {
  data: PurchasePage
  page: number
  disabled: boolean
  onPage: (page: number) => void
  onSelect: (id: string) => void
}) {
  const { t, i18n } = useTranslation()
  const table = useReactTable({
    data: props.data.items,
    columns: [],
    getCoreRowModel: getCoreRowModel(),
    manualPagination: true,
    rowCount: props.data.total,
    state: { pagination: { pageIndex: props.page - 1, pageSize: 10 } },
    onPaginationChange: (updater) => {
      if (props.disabled) return
      const next =
        typeof updater === 'function'
          ? updater({ pageIndex: props.page - 1, pageSize: 10 })
          : updater
      props.onPage(next.pageIndex + 1)
    },
  })
  return (
    <div className='flex flex-col gap-3'>
      <StaticDataTable
        data={props.data.items}
        getRowKey={(order) => order.id}
        emptyContent={t('No enterprise purchases yet.')}
        columns={[
          {
            id: 'business',
            header: t('Business order number'),
            cell: (order) => (
              <Button
                variant='link'
                className='h-auto max-w-full justify-start p-0 break-all whitespace-normal'
                disabled={props.disabled}
                onClick={() => props.onSelect(order.id)}
              >
                {order.business_no}
              </Button>
            ),
          },
          {
            id: 'amount',
            header: t('Contract CNY total (yuan)'),
            cell: (order) =>
              formatCNYFen(order.cny_fen, toIntlLocale(i18n.language)),
          },
          {
            id: 'status',
            header: t('Status'),
            cell: (order) =>
              ({
                pending: t('Awaiting bank receipt'),
                confirmed: t('Receipt confirmed'),
                cancelled: t('Cancelled'),
              })[order.status],
          },
        ]}
      />
      <DataTablePagination table={table} compact />
    </div>
  )
}
