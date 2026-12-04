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
import { useQuery } from '@tanstack/react-query'

import { onboardingRequest } from '@/features/auth/onboarding/api'
import { useAuthStore } from '@/stores/auth-store'

export interface ReferralOverview {
  enabled: boolean
  code: string
  total: number
  registration_enabled: boolean
  rebate_bps: number
  available_quota: number
  history_quota: number
  rewards_enabled: boolean
  items: {
    id: number
    user_id?: number
    inviter_id?: number
    masked_email?: string
    earned_quota?: number
    created_at: number
  }[]
  settlements: {
    id: number
    kind: string
    user_id?: number
    masked_email?: string
    credited_quota: number
    rate_bps: number
    quota: number
    created_at: number
  }[]
  settlement_total: number
}

export function useReferralOverview(userId?: number, page = 1) {
  const actor = useAuthStore((state) => state.auth.user?.id)
  return useQuery({
    queryKey: ['referrals', actor, userId ?? 'self', page],
    queryFn: ({ signal }) =>
      onboardingRequest<ReferralOverview>(
        userId ? `/api/referrals/users/${userId}` : '/api/referrals/self',
        {
          method: 'GET',
          authenticatedRead: true,
          signal,
          params: { p: page, page_size: 10 },
        }
      ),
    enabled: actor !== undefined,
    retry: false,
    gcTime: 0,
    meta: { errorToast: false },
  })
}
