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
import { isAxiosError } from 'axios'
import i18next from 'i18next'
import { useState, useEffect, useCallback, useRef } from 'react'
import { toast } from 'sonner'

import { useCopyToClipboard } from '@/hooks/use-copy-to-clipboard'
import { handleServerError } from '@/lib/handle-server-error'
import {
  getServerMessage,
  requireServerSuccess,
} from '@/lib/server-error-message'

import { getAffiliateCode, transferAffiliateQuota } from '../api'
import { generateAffiliateLink } from '../lib'

// ============================================================================
// Affiliate Hook
// ============================================================================

export function useAffiliate(options?: { fetchCode?: boolean }) {
  const intent = useRef<{ quota: number; operation_id: string } | null>(null)
  const pending = useRef(false)
  const [affiliateCode, setAffiliateCode] = useState<string>('')
  const [affiliateLink, setAffiliateLink] = useState<string>('')
  const [loading, setLoading] = useState(true)
  const [transferring, setTransferring] = useState(false)
  const { copyToClipboard } = useCopyToClipboard()

  // Fetch affiliate code
  const fetchAffiliateCode = useCallback(async () => {
    try {
      setLoading(true)
      const response = requireServerSuccess(await getAffiliateCode())

      if (response.success && response.data) {
        setAffiliateCode(response.data)
        const link = generateAffiliateLink(response.data)
        setAffiliateLink(link)
      }
    } catch (error) {
      handleServerError(error)
    } finally {
      setLoading(false)
    }
  }, [])

  // Copy affiliate link
  const copyAffiliateLink = useCallback(() => {
    copyToClipboard(affiliateLink)
  }, [affiliateLink, copyToClipboard])

  // Transfer affiliate quota to balance
  const transferQuota = useCallback(async (quota: number): Promise<boolean> => {
    if (pending.current) return false
    if (intent.current && intent.current.quota !== quota) {
      toast.error(
        i18next.t(
          'Retry the previous transfer amount before starting another transfer.'
        )
      )
      return false
    }
    pending.current = true
    setTransferring(true)
    try {
      intent.current ??= {
        quota,
        operation_id: crypto.randomUUID().replaceAll('-', ''),
      }
      const response = await transferAffiliateQuota(intent.current)

      if (typeof response.success === 'boolean') intent.current = null
      if (response.success) {
        toast.success(
          getServerMessage(response) || i18next.t('Transfer successful')
        )
        return true
      }

      handleServerError(response, i18next.t('Transfer failed'))
      return false
    } catch (error) {
      if (isAxiosError(error) && error.response) {
        const { status, data } = error.response
        if (
          status >= 400 &&
          status < 500 &&
          status !== 408 &&
          data?.success === false
        ) {
          intent.current = null
        }
      }
      handleServerError(error, i18next.t('Transfer failed'))
      return false
    } finally {
      pending.current = false
      setTransferring(false)
    }
  }, [])

  useEffect(() => {
    if (options?.fetchCode !== false) void fetchAffiliateCode()
  }, [fetchAffiliateCode, options?.fetchCode])

  return {
    affiliateCode,
    affiliateLink,
    loading,
    transferring,
    copyAffiliateLink,
    transferQuota,
    refetch: fetchAffiliateCode,
  }
}
