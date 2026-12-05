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
import i18next from 'i18next'
import { useState, useCallback, useRef } from 'react'
import { toast } from 'sonner'

import { handleServerError } from '@/lib/handle-server-error'

import {
  calculateAmount,
  calculateStripeAmount,
  calculateWaffoAmount,
  calculateWaffoPancakeAmount,
  requestPayment,
  requestStripePayment,
  isApiSuccess,
} from '../api'
import {
  buildStripeAmountRequest,
  isStripePayment,
  isWaffoPayment,
  isWaffoPancakePayment,
  submitPaymentForm,
} from '../lib'
import type { AmountRequest, AmountResponse } from '../types'

// ============================================================================
// Payment Hook
// ============================================================================

type AmountCalculator = (request: AmountRequest) => Promise<AmountResponse>

export interface PaymentAmountCalculators {
  regular: AmountCalculator
  stripe: AmountCalculator
  waffo: AmountCalculator
  waffoPancake: AmountCalculator
}

const defaultPaymentAmountCalculators: PaymentAmountCalculators = {
  regular: calculateAmount,
  stripe: calculateStripeAmount,
  waffo: calculateWaffoAmount,
  waffoPancake: calculateWaffoPancakeAmount,
}

export async function requestPaymentAmount(
  topupAmount: number,
  paymentType: string,
  calculators: PaymentAmountCalculators = defaultPaymentAmountCalculators
): Promise<number> {
  let calculator = calculators.regular
  if (isStripePayment(paymentType)) {
    calculator = calculators.stripe
  } else if (isWaffoPayment(paymentType)) {
    calculator = calculators.waffo
  } else if (isWaffoPancakePayment(paymentType)) {
    calculator = calculators.waffoPancake
  }

  const response = await calculator({ amount: topupAmount })
  if (!isApiSuccess(response) || !response.data) {
    return 0
  }

  return Number.parseFloat(response.data)
}

export function usePayment(
  options: {
    stripeCNYRate?: string
    stripeEnabled?: boolean
    stripeCreditMultiplier?: number
  } = {}
) {
  const [amount, setAmount] = useState<number>(0)
  const [creditedUSD, setCreditedUSD] = useState<number | undefined>()
  const quoteSequence = useRef(0)
  const cnyQuote = useRef<{
    amount: number
    rate: string
    quota: number
  } | null>(null)
  const [calculating, setCalculating] = useState(false)
  const [processing, setProcessing] = useState(false)

  // Keep only the latest quote: delayed responses must not overwrite newer input.
  const calculatePaymentAmount = useCallback(
    async (topupAmount: number, paymentType: string, reportError = false) => {
      const sequence = ++quoteSequence.current
      cnyQuote.current = null
      setCalculating(true)
      setAmount(0)
      setCreditedUSD(undefined)
      try {
        let calculatedAmount = 0
        let credited: number | undefined
        let quota = 0
        const rate = isStripePayment(paymentType)
          ? options.stripeCNYRate
          : undefined
        if (rate !== undefined) {
          const request = buildStripeAmountRequest(topupAmount, rate)
          if (!request) return 0
          if (!options.stripeEnabled) {
            // A preview cannot submit payments while the merchant is unavailable.
            calculatedAmount = topupAmount
            credited =
              (topupAmount / Number(rate)) *
              (options.stripeCreditMultiplier ?? 1)
          } else {
            const response = await calculateStripeAmount(request)
            if (!isApiSuccess(response)) {
              if (reportError && sequence === quoteSequence.current) {
                handleServerError(response, i18next.t('Payment request failed'))
              }
              return 0
            }
            if (
              !isApiSuccess(response) ||
              response.exchange_rate !== rate ||
              !response.credited_usd ||
              !Number.isSafeInteger(response.credited_quota) ||
              (response.credited_quota ?? 0) <= 0
            ) {
              return 0
            }
            calculatedAmount = Number(response.data)
            credited = Number(response.credited_usd)
            quota = response.credited_quota ?? 0
            if (
              !Number.isFinite(calculatedAmount) ||
              calculatedAmount !== topupAmount ||
              !Number.isFinite(credited) ||
              credited <= 0
            ) {
              return 0
            }
          }
        } else {
          calculatedAmount = await requestPaymentAmount(
            topupAmount,
            paymentType
          )
        }
        if (sequence !== quoteSequence.current) return 0
        if (rate !== undefined && options.stripeEnabled) {
          cnyQuote.current = { amount: topupAmount, rate, quota }
        }
        setAmount(calculatedAmount)
        setCreditedUSD(credited)
        return calculatedAmount
      } catch (error) {
        if (reportError && sequence === quoteSequence.current) {
          handleServerError(error, i18next.t('Payment request failed'))
        }
        return 0
      } finally {
        if (sequence === quoteSequence.current) setCalculating(false)
      }
    },
    [
      options.stripeCNYRate,
      options.stripeEnabled,
      options.stripeCreditMultiplier,
    ]
  )

  // Process payment
  const processPayment = useCallback(
    async (topupAmount: number, paymentType: string) => {
      try {
        setProcessing(true)

        const isStripe = isStripePayment(paymentType)
        const amount = Math.floor(topupAmount)
        const stripeRequest = buildStripeAmountRequest(
          topupAmount,
          options.stripeCNYRate
        )
        if (
          isStripe &&
          options.stripeCNYRate !== undefined &&
          (!options.stripeEnabled ||
            !stripeRequest ||
            calculating ||
            amount <= 0 ||
            creditedUSD === undefined ||
            cnyQuote.current?.amount !== topupAmount ||
            cnyQuote.current?.rate !== options.stripeCNYRate)
        ) {
          return false
        }

        const response = isStripe
          ? await requestStripePayment({
              ...(stripeRequest && options.stripeCNYRate !== undefined
                ? {
                    ...stripeRequest,
                    expected_credited_quota: cnyQuote.current?.quota,
                  }
                : { amount }),
              payment_method: 'stripe',
            })
          : await requestPayment({
              amount,
              payment_method: paymentType,
            })

        if (!isApiSuccess(response)) {
          handleServerError(response, i18next.t('Payment request failed'))
          return false
        }

        // Handle Stripe payment
        if (isStripe && response.data?.pay_link) {
          const payLink = response.data.pay_link as string
          const popup = window.open(payLink, '_blank', 'noopener,noreferrer')
          if (!popup) {
            window.location.assign(payLink)
          }
          toast.success(i18next.t('Redirecting to payment page...'))
          return true
        }

        // Handle non-Stripe payment
        if (!isStripe && response.data) {
          const url = (response as unknown as { url?: string }).url
          if (url) {
            submitPaymentForm(url, response.data)
            toast.success(i18next.t('Redirecting to payment page...'))
            return true
          }
        }

        return false
      } catch (error) {
        handleServerError(error, i18next.t('Payment request failed'))
        return false
      } finally {
        setProcessing(false)
      }
    },
    [options.stripeCNYRate, options.stripeEnabled, calculating, creditedUSD]
  )

  return {
    amount,
    creditedUSD,
    calculating,
    processing,
    calculatePaymentAmount,
    processPayment,
    setAmount,
  }
}
