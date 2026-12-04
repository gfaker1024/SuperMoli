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
import { expect, it } from 'vitest'

import { formatStripePaymentAmount } from '../currency'

it.each([
  [0, 'cny', 'CNY 0.00'],
  [1000, 'cny', 'CNY 10.00'],
  [1000, 'jpy', 'JPY 1,000'],
  [1045, 'huf', 'HUF 10.45'],
  [80045, 'twd', 'TWD 800.45'],
  [500, 'isk', 'ISK 5.00'],
  [500, 'ugx', 'UGX 5.00'],
  [1230, 'kwd', 'KWD 1.230'],
  [9007199254740991, 'usd', 'USD 90,071,992,547,409.91'],
])('formats Stripe minor units %s %s as %s', (amount, currency, expected) => {
  expect(
    formatStripePaymentAmount(amount, currency, 'en').replaceAll('\u00a0', ' ')
  ).toBe(expected)
})

it.each([
  [undefined, undefined],
  [0, undefined],
  [-1, 'usd'],
  [1.5, 'usd'],
  [Number.MAX_SAFE_INTEGER + 1, 'usd'],
  [1000, 'bad-currency'],
])(
  'does not invent payment amounts from incomplete receipts %s %s',
  (amount, currency) => {
    expect(formatStripePaymentAmount(amount, currency, 'en')).toBe('-')
  }
)
