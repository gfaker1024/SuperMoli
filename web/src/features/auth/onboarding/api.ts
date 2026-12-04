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

import { api } from '@/lib/api'
import {
  AuthOperationError,
  authRequestOptions,
} from '@/lib/secure-verification'

export async function onboardingRequest<T>(
  path: string,
  options: {
    body?: unknown
    signal?: AbortSignal
    admin?: boolean
    method?: 'GET' | 'POST'
    params?: Record<string, string | number>
    operation?: string
    authenticatedRead?: boolean
    proof?: string
  } = {}
): Promise<T> {
  try {
    const response = await api.request<{ success: boolean; data: T }>({
      ...authRequestOptions,
      url: path,
      method: options.method ?? 'POST',
      data: options.body,
      params: options.params,
      signal: options.signal,
      headers: {
        ...(options.operation ? { 'Idempotency-Key': options.operation } : {}),
        ...(options.proof ? { 'X-Security-Proof': options.proof } : {}),
      },
      // Only explicitly authenticated GETs may use the native 401 refresh and
      // retry flow. Anonymous proofs and mutations must never be replayed.
      skipAuthRefresh: !(options.authenticatedRead && options.method === 'GET'),
      singleUseAuthorization:
        options.admin === true && options.method !== 'GET',
    })
    if (!response.data.success) throw new AuthOperationError('Operation failed')
    return response.data.data
  } catch (error) {
    // Axios config/cause contains passwords and proof bodies. Never retain it in UI/query errors.
    const status = axios.isAxiosError(error)
      ? error.response?.status
      : undefined
    if (
      status === 400 &&
      path === '/api/onboarding/signup/email' &&
      axios.isAxiosError(error) &&
      error.response?.data?.code === 'ONBOARDING_REFERRAL_INVALID'
    ) {
      throw new AuthOperationError(
        'Referral code is invalid or disabled. Check the code and try again.',
        'ONBOARDING_REFERRAL_INVALID'
      )
    }
    if (
      status === 400 &&
      path === '/api/onboarding/signup/complete' &&
      axios.isAxiosError(error) &&
      error.response?.data?.code === 'ONBOARDING_PASSWORD_INVALID'
    ) {
      throw new AuthOperationError(
        'Password must contain between 8 and 128 characters.',
        'ONBOARDING_PASSWORD_INVALID'
      )
    }
    let message = 'Operation failed'
    if (!status || status >= 500) {
      message = 'Check the account or invitation before retrying.'
    }
    if (status === 503 || status === 404) {
      message =
        'Account entry is not available. Please contact the administrator.'
    }
    if (status === 429) {
      message = 'Too many requests. Please wait before trying again.'
    }
    if (status === 401 || status === 403) message = 'Access denied'
    throw new AuthOperationError(message, status ? String(status) : 'UNCERTAIN')
  }
}

export async function getOnboardingStatus(signal: AbortSignal) {
  return onboardingRequest<Record<string, unknown>>('/api/status', {
    method: 'GET',
    signal,
  })
}
