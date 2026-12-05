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
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { toIntlLocale } from '@/i18n/languages'
import { formatCNYFen } from '@/lib/currency'
import { formatNumber } from '@/lib/format'

import type { Purchase } from './api'
import type { PurchaseReview } from './intent'

export function PurchaseDetails(props: { order: Purchase }) {
  const { t, i18n } = useTranslation()
  const order = props.order
  const locale = toIntlLocale(i18n.language)
  return (
    <dl className='grid min-w-0 gap-3 text-sm sm:grid-cols-2'>
      {[
        [t('Business order number'), order.business_no],
        [t('User ID'), formatNumber(order.user_id, locale)],
        [t('Contract CNY total (yuan)'), formatCNYFen(order.cny_fen, locale)],
        [
          t('Native USD-equivalent units'),
          formatNumber(order.native_units, locale),
        ],
        [t('Native quota snapshot'), formatNumber(order.native_quota, locale)],
        [t('Quota per unit snapshot'), order.quota_per_unit],
        [t('Quote version'), order.quote_version],
        [t('Receiving account alias'), order.receiving_account],
        ...(order.receipt_reference
          ? [[t('Bank receipt reference'), order.receipt_reference]]
          : []),
        [t('Created by'), formatNumber(order.created_by, locale)],
        ...(order.confirmed_by
          ? [[t('Confirmed by'), formatNumber(order.confirmed_by, locale)]]
          : []),
        ...(order.cancelled_by
          ? [[t('Cancelled by'), formatNumber(order.cancelled_by, locale)]]
          : []),
      ].map(([label, value]) => (
        <div key={label} className='min-w-0'>
          <dt className='text-muted-foreground'>{label}</dt>
          <dd className='break-all'>{value}</dd>
        </div>
      ))}
      <div className='min-w-0 sm:col-span-2'>
        <dt className='text-muted-foreground'>
          {order.status === 'confirmed'
            ? t('Successful top-up order')
            : t('Purchase ID')}
        </dt>
        <dd className='flex items-center gap-2'>
          <span className='min-w-0 break-all'>
            {order.status === 'confirmed' ? order.trade_no : order.id}
          </span>
          <CopyButton
            value={order.status === 'confirmed' ? order.trade_no : order.id}
          />
        </dd>
      </div>
    </dl>
  )
}

export function PurchaseReviewDetails(props: {
  review: PurchaseReview
  userId: number
  order?: Purchase
}) {
  const { t, i18n } = useTranslation()
  const body = props.review.body
  const locale = toIntlLocale(i18n.language)
  const labels: Record<string, string> = {
    user_id: t('User ID'),
    business_no: t('Business order number'),
    cny_fen: t('Contract CNY total (yuan)'),
    paid_cny_fen: t('Actual CNY amount (yuan)'),
    native_units: t('Native USD-equivalent units'),
    quote_version: t('Quote version'),
    receiving_account: t('Receiving account alias'),
    receipt_reference: t('Bank receipt reference'),
    customer_ref: t('Enterprise reference'),
    formal_group: t('Formal group'),
  }
  return (
    <dl className='flex min-w-0 flex-col gap-2 text-sm'>
      <div>
        <dt>{t('User ID')}</dt>
        <dd>{formatNumber(props.userId, locale)}</dd>
      </div>
      {props.review.purchaseId && (
        <div>
          <dt>{t('Purchase ID')}</dt>
          <dd className='break-all'>{props.review.purchaseId}</dd>
        </div>
      )}
      {props.order && props.order.id === props.review.purchaseId && (
        <div className='flex flex-col gap-2 border-y py-2'>
          <div>
            <dt>{t('Business order number')}</dt>
            <dd className='break-all'>{props.order.business_no}</dd>
          </div>
          <div>
            <dt>{t('Quote version')}</dt>
            <dd className='break-all'>{props.order.quote_version}</dd>
          </div>
          <div>
            <dt>{t('Native USD-equivalent units')}</dt>
            <dd>{formatNumber(props.order.native_units, locale)}</dd>
          </div>
        </div>
      )}
      {Object.entries(body)
        .filter(([key]) => key !== 'user_id')
        .map(([key, value]) => (
          <div key={key}>
            <dt className='text-muted-foreground'>{labels[key]}</dt>
            <dd className='break-all'>
              {key === 'cny_fen' || key === 'paid_cny_fen'
                ? formatCNYFen(Number(value), locale)
                : String(value)}
            </dd>
          </div>
        ))}
      <div>
        <dt className='text-muted-foreground'>{t('Operation ID')}</dt>
        <dd className='break-all'>{props.review.intent.operation}</dd>
      </div>
    </dl>
  )
}
