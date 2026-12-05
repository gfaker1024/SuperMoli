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
import type { InvitationValues } from '@/features/auth/onboarding/schema'

export interface Invitation {
  id: string
  email: string
  source_id: string
  customer_kind: 'small_b' | 'enterprise'
  approval_ref: string
  created_at: number
  expires_at: number
  used_at: number
  used_by: number
  revoked_at: number
}
export interface InvitationItem {
  invite: Invitation
  state: 'available' | 'expired' | 'revoked' | 'used'
}
export interface InvitationResult extends InvitationItem {
  code: string
  activation_available: boolean
}
export interface InvitationDetail extends InvitationItem {
  events: {
    id: number
    action: string
    actor_user_id: number
    reason_code: string
    created_at: number
  }[]
}

export function listInvitations(
  page: number,
  source: string,
  state: string,
  signal: AbortSignal
) {
  return onboardingRequest<{ items: InvitationItem[]; total: number }>(
    '/api/onboarding/invites',
    {
      method: 'GET',
      admin: true,
      authenticatedRead: true,
      params: { p: page, page_size: 10, source_id: source, state },
      signal,
    }
  )
}
export function issueInvitation(
  values: InvitationValues,
  operation: string,
  signal: AbortSignal
) {
  return onboardingRequest<InvitationResult>('/api/onboarding/invites', {
    body: values,
    admin: true,
    signal,
    operation,
  })
}
