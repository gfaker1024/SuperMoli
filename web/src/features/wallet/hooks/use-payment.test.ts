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
import { act, renderHook } from '@testing-library/react'
import { afterEach, describe, expect, test, vi } from 'vitest'

import * as errors from '@/lib/handle-server-error'

import * as api from '../api'
import { PAYMENT_TYPES } from '../constants'
import { buildStripeAmountRequest } from '../lib/payment'
import type { AmountResponse } from '../types'
import { requestPaymentAmount, usePayment } from './use-payment'

afterEach(() => vi.restoreAllMocks())

test('read-only CNY preview includes the server supplied group multiplier', async () => {
  const { result } = renderHook(() =>
    usePayment({
      stripeCNYRate: '6.7',
      stripeEnabled: false,
      stripeCreditMultiplier: 2,
    })
  )
  await act(async () => {
    await result.current.calculatePaymentAmount(20.1, PAYMENT_TYPES.STRIPE)
  })
  expect(result.current.creditedUSD).toBe(6)
})

test('an explicitly requested failed CNY quote explains the failure', async () => {
  const report = vi
    .spyOn(errors, 'handleServerError')
    .mockImplementation(() => undefined)
  const failure = {
    message: 'error',
    data: 'The top-up rate has changed. Refresh the page and try again',
  }
  vi.spyOn(api, 'calculateStripeAmount').mockResolvedValue(failure)
  const { result } = renderHook(() =>
    usePayment({ stripeCNYRate: '6.7', stripeEnabled: true })
  )
  await act(async () => {
    await result.current.calculatePaymentAmount(10, PAYMENT_TYPES.STRIPE, true)
  })
  expect(report).toHaveBeenCalled()
  expect(result.current.creditedUSD).toBeUndefined()
})

test('a CNY checkout requires a current successful quote for the exact amount', async () => {
  vi.spyOn(api, 'calculateStripeAmount').mockResolvedValue({
    message: 'success',
    data: '10.00',
    credited_usd: '1.492538',
    credited_quota: 746269,
    exchange_rate: '6.7',
  })
  const pay = vi
    .spyOn(api, 'requestStripePayment')
    .mockResolvedValue({ message: 'error', data: { pay_link: '' } })
  const { result } = renderHook(() =>
    usePayment({ stripeCNYRate: '6.7', stripeEnabled: true })
  )
  await act(async () => {
    await result.current.calculatePaymentAmount(10, PAYMENT_TYPES.STRIPE)
  })
  expect(result.current.amount).toBe(10)
  await act(async () => {
    expect(await result.current.processPayment(20, PAYMENT_TYPES.STRIPE)).toBe(
      false
    )
  })
  expect(pay).not.toHaveBeenCalled()
  await act(async () => {
    await result.current.processPayment(10, PAYMENT_TYPES.STRIPE)
  })
  expect(pay).toHaveBeenCalledWith({
    amount: 0,
    amount_cny_minor: 1000,
    expected_exchange_rate: '6.7',
    expected_credited_quota: 746269,
    payment_method: 'stripe',
  })
})

test('a late quote cannot overwrite newer input, and a failed quote clears credit', async () => {
  let resolveOld!: (value: AmountResponse) => void
  const old = new Promise<AmountResponse>((resolve) => {
    resolveOld = resolve
  })
  vi.spyOn(api, 'calculateStripeAmount')
    .mockReturnValueOnce(old)
    .mockResolvedValueOnce({
      message: 'success',
      data: '20.10',
      credited_usd: '3.000000',
      credited_quota: 1500000,
      exchange_rate: '6.7',
    })
    .mockRejectedValueOnce(new Error('offline'))
  const { result } = renderHook(() =>
    usePayment({ stripeCNYRate: '6.7', stripeEnabled: true })
  )
  let first!: Promise<number>
  act(() => {
    first = result.current.calculatePaymentAmount(10, PAYMENT_TYPES.STRIPE)
  })
  await act(async () => {
    await result.current.calculatePaymentAmount(20.1, PAYMENT_TYPES.STRIPE)
  })
  await act(async () => {
    resolveOld({
      message: 'success',
      data: '10.00',
      credited_usd: '1.492538',
      credited_quota: 746269,
      exchange_rate: '6.7',
    })
    await first
  })
  expect(result.current.amount).toBe(20.1)
  expect(result.current.creditedUSD).toBe(3)
  await act(async () => {
    await result.current.calculatePaymentAmount(10, PAYMENT_TYPES.STRIPE)
  })
  expect(result.current.amount).toBe(0)
  expect(result.current.creditedUSD).toBeUndefined()
})

test('CNY requests preserve integer cents and bind the displayed rate while legacy units remain unchanged', () => {
  expect(buildStripeAmountRequest(10.01, '6.7')).toEqual({
    amount: 0,
    amount_cny_minor: 1001,
    expected_exchange_rate: '6.7',
  })
  expect(buildStripeAmountRequest(20)).toEqual({ amount: 20 })
  for (const amount of [
    9.99,
    2000.01,
    10.001,
    Number.NaN,
    Number.POSITIVE_INFINITY,
  ]) {
    expect(buildStripeAmountRequest(amount, '6.7')).toBeNull()
  }
})

describe('payment amount routing', () => {
  test('uses the dedicated Waffo amount calculator', async () => {
    const calls: string[] = []
    const amount = await requestPaymentAmount(120, PAYMENT_TYPES.WAFFO, {
      regular: async () => {
        calls.push('regular')
        return { success: true, data: '1' }
      },
      stripe: async () => {
        calls.push('stripe')
        return { success: true, data: '2' }
      },
      waffo: async (request) => {
        calls.push(`waffo:${request.amount}`)
        return { success: true, data: '18.75' }
      },
      waffoPancake: async () => {
        calls.push('pancake')
        return { success: true, data: '4' }
      },
    })

    expect(amount).toBe(18.75)
    expect(calls).toEqual(['waffo:120'])
  })
})
