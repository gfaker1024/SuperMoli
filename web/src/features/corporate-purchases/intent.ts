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
import { z } from 'zod'

import {
  purchaseRequest,
  type Action,
  type Admission,
  type Purchase,
  type PurchaseBody,
  type PurchasePage,
} from './api'

const id = z.string().regex(/^[a-f0-9]{32}$/)
const intentSchema = z
  .object({
    version: z.literal(1),
    kind: z.enum(['create', 'confirm', 'activate', 'cancel']),
    operation: id,
    purchaseId: id.optional(),
    fingerprint: z.string().regex(/^[a-f0-9]{64}$/),
  })
  .strict()
  .refine((value) => value.kind === 'create' || value.purchaseId !== undefined)
export type PurchaseIntent = z.infer<typeof intentSchema>
export interface PurchaseReview {
  kind: Action
  body: PurchaseBody
  purchaseId?: string
  intent: PurchaseIntent
}

export function intentKey(actor: number, user: number) {
  return `supermoli.corporate-purchase.v1.${actor}.${user}`
}
export function readIntent(key: string): PurchaseIntent | null {
  const raw = sessionStorage.getItem(key)
  return raw === null ? null : intentSchema.parse(JSON.parse(raw))
}
export async function fingerprint(body: PurchaseBody) {
  const canonical = JSON.stringify(
    Object.fromEntries(
      Object.entries(body).sort(([a], [b]) => a.localeCompare(b))
    )
  )
  const digest = await crypto.subtle.digest(
    'SHA-256',
    new TextEncoder().encode(canonical)
  )
  return Array.from(new Uint8Array(digest), (value) =>
    value.toString(16).padStart(2, '0')
  ).join('')
}

/** A successful read is required before any retry. Reads never submit writes. */
export async function reconcileIntent(
  intent: PurchaseIntent,
  userId: number,
  signal?: AbortSignal
): Promise<Purchase | null> {
  if (intent.kind === 'create') {
    const page = await purchaseRequest<PurchasePage>(
      `?user_id=${userId}&operation_id=${intent.operation}&p=1&page_size=10`,
      { signal }
    )
    if (page.items.length === 0 && page.total === 0) return null
    if (page.items.length !== 1 || page.items[0].user_id !== userId) {
      throw new Error('Purchase reconciliation conflict')
    }
    return page.items[0]
  }
  const order = await purchaseRequest<Purchase>(`/${intent.purchaseId}`, {
    signal,
  })
  if (order.user_id !== userId) {
    throw new Error('Purchase reconciliation conflict')
  }
  if (intent.kind === 'cancel') {
    if (order.status === 'cancelled') return order
    if (order.status === 'pending') return null
    throw new Error('Purchase reconciliation conflict')
  }
  if (intent.kind === 'confirm') {
    if (order.status === 'pending') return null
    if (
      order.status !== 'confirmed' ||
      (await fingerprint({
        paid_cny_fen: order.cny_fen,
        receiving_account: order.receiving_account,
        receipt_reference: order.receipt_reference,
      })) !== intent.fingerprint
    ) {
      throw new Error('Purchase reconciliation conflict')
    }
    return order
  }
  const result = await purchaseRequest<Admission>(`/${order.id}/admission`, {
    signal,
  })
  if (result.user_id !== userId) {
    throw new Error('Purchase reconciliation conflict')
  }
  // Another confirmed purchase may already have established formal admission.
  // That also needs no new activation or wallet credit; the overview shows its basis.
  return result.admission.state === 'formal' ? order : null
}

export function parseCNY(text: string): number {
  if (!/^\d+(?:\.\d{1,2})?$/.test(text.trim())) {
    throw new Error('Invalid purchase fields')
  }
  const [whole, fraction = ''] = text.trim().split('.')
  const cents = BigInt(whole) * 100n + BigInt(fraction.padEnd(2, '0'))
  if (cents <= 0n || cents > BigInt(Number.MAX_SAFE_INTEGER)) {
    throw new Error('Invalid purchase fields')
  }
  return Number(cents)
}
export function positiveUnits(text: string): number {
  if (!/^\d+$/.test(text.trim())) throw new Error('Invalid purchase fields')
  const value = Number(text)
  if (!Number.isSafeInteger(value) || value <= 0) {
    throw new Error('Invalid purchase fields')
  }
  return value
}
