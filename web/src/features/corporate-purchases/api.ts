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
import axios from 'axios'

import type { TrialOverview } from '@/features/enterprise-trials/api'
import { api } from '@/lib/api'
import { authRequestOptions } from '@/lib/secure-verification'

export interface Purchase {
  id: string
  business_no: string
  user_id: number
  cny_fen: number
  native_units: number
  native_quota: number
  quota_per_unit: string
  quote_version: string
  receiving_account: string
  trade_no: string
  status: 'pending' | 'confirmed' | 'cancelled'
  receipt_reference: string
  created_by: number
  created_at: number
  confirmed_by: number
  confirmed_at: number
  cancelled_by: number
  cancelled_at: number
}
export interface PurchaseConfig {
  receiving_accounts: string[]
  formal_group: string
  payment_ready: boolean
}
export interface PurchasePage {
  items: Purchase[]
  total: number
}
export interface Admission {
  purchase_id: string
  user_id: number
  admission: TrialOverview
}
export type Action = 'create' | 'confirm' | 'activate' | 'cancel'
export type PurchaseBody = Record<string, string | number>

export class PurchaseError extends Error {
  constructor(
    readonly status = 0,
    readonly code = ''
  ) {
    super(
      'Unable to verify the purchase. Check the original operation before retrying.'
    )
  }
}

// Do not retain Axios causes: they may contain single-use proof headers or a bank reference.
export async function purchaseRequest<T>(
  path: string,
  options?: {
    body?: PurchaseBody
    operation?: string
    proof?: string
    signal?: AbortSignal
  }
): Promise<T> {
  const write = options?.body !== undefined
  try {
    const { data } = await api.request<{
      success: boolean
      data?: T
      code?: string
    }>({
      ...authRequestOptions,
      method: write ? 'POST' : 'GET',
      url: `/api/corporate/purchases${path}`,
      data: options?.body,
      signal: options?.signal,
      skipAuthRefresh: write,
      singleUseAuthorization: write,
      headers: {
        ...(options?.operation ? { 'Idempotency-Key': options.operation } : {}),
        ...(options?.proof ? { 'X-Security-Proof': options.proof } : {}),
      },
    })
    if (!data.success || data.data === undefined) {
      throw new PurchaseError(200, data.code)
    }
    return data.data
  } catch (error) {
    if (error instanceof PurchaseError) throw error
    throw new PurchaseError(
      axios.isAxiosError(error) ? error.response?.status : 0
    )
  }
}
