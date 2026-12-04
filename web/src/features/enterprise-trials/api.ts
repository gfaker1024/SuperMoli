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
import { onboardingRequest } from '@/features/auth/onboarding/api'

export interface TrialStatus {
  state:
    | 'none'
    | 'pending'
    | 'active'
    | 'expired'
    | 'exhausted'
    | 'blocked'
    | 'formal'
  expires_at: number
  amount_total: number
  amount_used: number
  amount_remaining: number
  models: string[]
  group: string
}
export interface TrialOverview extends TrialStatus {
  invite_id: string
  customer_ref: string
  conversion_ref: string
  grant_ready: boolean
  convert_ready: boolean
  grant_amount: number
  grant_models: string[]
  formal_group: string
}
export function getTrialOverview(userId: number, signal?: AbortSignal) {
  return onboardingRequest<TrialOverview>(
    `/api/enterprise/trials/users/${userId}/overview`,
    { method: 'GET', admin: true, authenticatedRead: true, signal }
  )
}
export function getTrialSelf(signal: AbortSignal) {
  return onboardingRequest<TrialStatus>('/api/enterprise/trials/self', {
    method: 'GET',
    authenticatedRead: true,
    signal,
  })
}
export function changeTrial(
  action: 'grant' | 'convert',
  body: Record<string, string | number>,
  operation: string,
  proof?: string
) {
  return onboardingRequest<unknown>(`/api/enterprise/trials/${action}`, {
    admin: true,
    operation,
    proof,
    body,
  })
}
