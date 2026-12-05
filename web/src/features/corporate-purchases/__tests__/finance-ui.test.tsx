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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError, type InternalAxiosRequestConfig } from 'axios'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import en from '@/i18n/locales/en.json'
import fr from '@/i18n/locales/fr.json'
import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import CorporatePurchaseDialog from '../admin-dialog'
import type { Purchase } from '../api'
import { intentKey } from '../intent'

const originalAdapter = api.defaults.adapter
const clients: QueryClient[] = []
let order: Purchase
let writes: InternalAxiosRequestConfig[]
let verifications: Record<string, unknown>[]
let lost: 'before' | 'after' | null
let formal: boolean
let readFailure: boolean
let businessFailure: boolean
function response(config: InternalAxiosRequestConfig, data: unknown) {
  return {
    config,
    data: { success: true, data },
    status: 200,
    statusText: 'OK',
    headers: {},
  }
}
beforeEach(() => {
  order = {
    id: 'b'.repeat(32),
    business_no: 'BUY-001',
    user_id: 9,
    cny_fen: 73001,
    native_units: 100,
    native_quota: 50000000,
    quota_per_unit: '500000',
    quote_version: 'V1',
    receiving_account: 'corp-cny-01',
    trade_no: `CORP${'b'.repeat(32)}`,
    status: 'pending',
    receipt_reference: '',
    created_by: 1,
    created_at: 1,
    confirmed_by: 0,
    confirmed_at: 0,
    cancelled_by: 0,
    cancelled_at: 0,
  }
  writes = []
  verifications = []
  lost = null
  formal = false
  readFailure = false
  businessFailure = false
  sessionStorage.clear()
  useAuthStore.getState().auth.setBundle({
    access_token: 'synthetic-session',
    token_type: 'Bearer',
    access_expires_at: 9999999999,
    user: { id: 1, username: 'finance', role: 100 },
    session: {
      sid: 'fixture',
      current: true,
      login_method: 'password',
      ip: '',
      user_agent: '',
      created_at: 1,
      last_active_at: 1,
      expires_at: 9999999999,
    },
  })
  api.defaults.adapter = async (config) => {
    const url = config.url ?? ''
    if (url === '/api/verify/methods') {
      return response(config, {
        scope: config.params.scope,
        methods: [{ method: '2fa', available: true }],
        oauth_providers: [],
        password_encryption_enabled: false,
      })
    }
    if (url === '/api/verify') {
      const body = JSON.parse(config.data)
      verifications.push(body)
      return response(config, {
        scope: body.scope,
        proof_token: 'synthetic-single-use',
        method: '2fa',
        expires_at: 9999999999,
      })
    }
    if (url.endsWith('/config')) {
      return response(config, {
        receiving_accounts: ['corp-cny-01'],
        formal_group: 'enterprise',
        payment_ready: true,
      })
    }
    if (config.method === 'post') {
      writes.push(config)
      if (businessFailure) {
        return {
          ...response(config, null),
          data: { success: false, code: 'CORPORATE_PURCHASE_CONFLICT' },
        }
      }
      if (lost === 'before') {
        lost = null
        throw new AxiosError('lost', 'ERR_NETWORK', config)
      }
      const body = JSON.parse(config.data)
      if (url.endsWith('/confirm')) {
        order = {
          ...order,
          status: 'confirmed',
          receipt_reference: body.receipt_reference,
          confirmed_by: 1,
          confirmed_at: 2,
        }
      }
      if (url.endsWith('/activate')) formal = true
      if (url.endsWith('/cancel')) {
        order = { ...order, status: 'cancelled', cancelled_by: 1 }
      }
      if (lost === 'after') {
        lost = null
        throw new AxiosError('lost', 'ERR_NETWORK', config)
      }
      return response(
        config,
        url.endsWith('/activate') ? { state: 'formal' } : order
      )
    }
    if (readFailure) throw new AxiosError('read failed', 'ERR_NETWORK', config)
    if (url.endsWith('/admission')) {
      return response(config, {
        user_id: 9,
        purchase_id: order.id,
        admission: {
          state: formal ? 'formal' : 'pending',
          customer_ref: '',
          conversion_ref: formal ? order.trade_no : '',
        },
      })
    }
    if (url.includes('?')) {
      return response(config, {
        items: url.includes('operation_id=') ? [] : [order],
        total: url.includes('operation_id=') ? 0 : 1,
      })
    }
    return response(config, order)
  }
})
afterEach(() => {
  vi.unstubAllGlobals()
  cleanup()
  clients.forEach((client) => client.clear())
  clients.length = 0
  api.defaults.adapter = originalAdapter
  sessionStorage.clear()
  useAuthStore.getState().auth.reset('complete')
})
function show(
  child = (
    <CorporatePurchaseDialog
      userId={9}
      username='enterprise-nine'
      onClose={() => {}}
    />
  )
) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  clients.push(client)
  return render(
    <QueryClientProvider client={client}>{child}</QueryClientProvider>
  )
}
async function openOrder() {
  await userEvent.click(await screen.findByRole('button', { name: 'BUY-001' }))
  await screen.findByLabelText('Actual CNY amount (yuan)')
}
async function prepare(amount = '730.01', reference = 'bank-001') {
  await userEvent.type(
    screen.getByLabelText('Actual CNY amount (yuan)'),
    amount
  )
  await userEvent.type(
    screen.getByLabelText('Bank receipt reference'),
    reference
  )
  await userEvent.click(
    screen.getByRole('button', { name: 'Confirm bank receipt' })
  )
}
async function approve() {
  await userEvent.click(
    within(await screen.findByRole('alertdialog')).getByRole('button', {
      name: 'Confirm',
    })
  )
}
async function verify() {
  await userEvent.type(
    await screen.findByLabelText('Authenticator code or backup code'),
    '123456'
  )
  await userEvent.click(screen.getByRole('button', { name: 'Verify' }))
}
it('partial receipts are rejected; cancelling native verification sends no write', async () => {
  show()
  await openOrder()
  await prepare('730.00')
  expect(
    await screen.findByText(
      'Enter the full CNY amount with at most two decimal places.'
    )
  ).toBeVisible()
  expect(writes).toHaveLength(0)
  await userEvent.clear(screen.getByLabelText('Actual CNY amount (yuan)'))
  await userEvent.type(
    screen.getByLabelText('Actual CNY amount (yuan)'),
    '730.01'
  )
  await userEvent.click(
    screen.getByRole('button', { name: 'Confirm bank receipt' })
  )
  await approve()
  await screen.findByLabelText('Authenticator code or backup code')
  expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
  await screen.findByRole('button', { name: 'Confirm bank receipt' })
  expect(writes).toHaveLength(0)
  expect(sessionStorage.length).toBe(0)
})
it('confirmation binds the exact normalized context; activation uses a separate scope and write', async () => {
  show()
  await openOrder()
  await prepare()
  await approve()
  await verify()
  await screen.findByText('Receipt confirmed — awaiting formal access')
  expect(writes).toHaveLength(1)
  expect(writes[0].skipAuthRefresh).toBe(true)
  expect(writes[0].singleUseAuthorization).toBe(true)
  expect(verifications[0]).toMatchObject({
    scope: 'admin.corporate_purchase.confirm',
    context: {
      purchase_id: order.id,
      operation_id: writes[0].headers.get('Idempotency-Key'),
      paid_cny_fen: 73001,
      receiving_account: 'corp-cny-01',
      receipt_reference: 'BANK-001',
    },
  })
  expect(writes[0].headers.get('X-Security-Proof')).toBe('synthetic-single-use')
  await userEvent.type(
    screen.getByLabelText('Enterprise reference'),
    'enterprise-nine'
  )
  await userEvent.click(
    screen.getByRole('button', { name: 'Activate formal access' })
  )
  await approve()
  await verify()
  await screen.findByText('Formal access active')
  expect(writes).toHaveLength(2)
  expect(verifications[1]).toMatchObject({
    scope: 'admin.corporate_purchase.activate',
    context: {
      purchase_id: order.id,
      operation_id: writes[1].headers.get('Idempotency-Key'),
      user_id: 9,
      customer_ref: 'enterprise-nine',
      formal_group: 'enterprise',
    },
  })
  expect(sessionStorage.length).toBe(0)
})
it('a lost committed receipt survives remount and reconciles without storing secrets or repeating credit', async () => {
  lost = 'after'
  const view = show()
  await openOrder()
  await prepare()
  await approve()
  await verify()
  await screen.findByRole('button', { name: 'Check original operation' })
  const saved = sessionStorage.getItem(intentKey(1, 9)) ?? ''
  expect(saved).not.toContain('BANK-001')
  expect(saved).not.toContain('synthetic-single-use')
  expect(saved).not.toContain('123456')
  view.unmount()
  show()
  await userEvent.click(
    await screen.findByRole('button', { name: 'Check original operation' })
  )
  await screen.findByText('Receipt confirmed — awaiting formal access')
  expect(writes).toHaveLength(1)
  expect(sessionStorage.length).toBe(0)
})
it('an uncommitted receipt resumes the original operation after fresh proof and rejects changed fields', async () => {
  lost = 'before'
  const view = show()
  await openOrder()
  await prepare()
  await approve()
  await verify()
  await screen.findByRole('button', { name: 'Check original operation' })
  const operation = writes[0].headers.get('Idempotency-Key')
  view.unmount()
  show()
  await openOrder()
  await prepare('730.01', 'BANK-DIFFERENT')
  await screen.findByText('Resume the original operation with the same fields.')
  expect(writes).toHaveLength(1)
  await userEvent.clear(screen.getByLabelText('Bank receipt reference'))
  await userEvent.type(
    screen.getByLabelText('Bank receipt reference'),
    'BANK-001'
  )
  await userEvent.click(
    screen.getByRole('button', { name: 'Confirm bank receipt' })
  )
  await approve()
  await verify()
  await screen.findByText('Receipt confirmed — awaiting formal access')
  expect(writes).toHaveLength(2)
  expect(writes[1].headers.get('Idempotency-Key')).toBe(operation)
})
it('failed reconciliation never authorizes another POST', async () => {
  lost = 'before'
  const view = show()
  await openOrder()
  await prepare()
  await approve()
  await verify()
  await screen.findByRole('button', { name: 'Check original operation' })
  view.unmount()
  readFailure = true
  show()
  await userEvent.click(
    await screen.findByRole('button', { name: 'Check original operation' })
  )
  await waitFor(() =>
    expect(
      screen.getByRole('button', { name: 'Check original operation' })
    ).toBeEnabled()
  )
  expect(writes).toHaveLength(1)
  expect(sessionStorage.length).toBe(1)
})
it('business success=false keeps the original operation and never claims receipt confirmation', async () => {
  businessFailure = true
  show()
  await openOrder()
  await prepare()
  await approve()
  await verify()
  await screen.findByRole('button', { name: 'Check original operation' })
  expect(
    screen.queryByText('Receipt confirmed — awaiting formal access')
  ).not.toBeInTheDocument()
  expect(sessionStorage.length).toBe(1)
  expect(writes).toHaveLength(1)
})
it('a quote writes exact contract cents and integer units only after review', async () => {
  show()
  await userEvent.click(
    await screen.findByRole('button', { name: 'Create purchase quote' })
  )
  await userEvent.type(
    screen.getByLabelText('Business order number'),
    'buy-001'
  )
  await userEvent.type(
    screen.getByLabelText('Contract CNY total (yuan)'),
    '730.01'
  )
  await userEvent.type(
    screen.getByLabelText('Native USD-equivalent units'),
    '100'
  )
  await userEvent.type(screen.getByLabelText('Quote version'), 'v1')
  await userEvent.click(
    screen
      .getAllByRole('button', { name: 'Create purchase quote' })
      .at(-1) as HTMLElement
  )
  expect(writes).toHaveLength(0)
  await approve()
  await waitFor(() => expect(writes).toHaveLength(1))
  expect(JSON.parse(writes[0].data)).toEqual({
    user_id: 9,
    business_no: 'BUY-001',
    cny_fen: 73001,
    native_units: 100,
    quote_version: 'V1',
    receiving_account: 'corp-cny-01',
  })
  expect(verifications).toHaveLength(0)
})
it('keyboard opens an order and switching language retains the original CNY receipt', async () => {
  const i18n = createInstance()
  await i18n.init({
    lng: 'en',
    fallbackLng: 'en',
    resources: { en, fr },
    interpolation: { escapeValue: false },
  })
  show(
    <I18nextProvider i18n={i18n}>
      <CorporatePurchaseDialog
        userId={9}
        username='enterprise-nine'
        onClose={() => {}}
      />
    </I18nextProvider>
  )
  const button = await screen.findByRole('button', { name: 'BUY-001' })
  button.focus()
  await userEvent.keyboard('{Enter}')
  await screen.findByLabelText('Actual CNY amount (yuan)')
  await i18n.changeLanguage('fr')
  await screen.findByLabelText(fr.translation['Actual CNY amount (yuan)'])
  expect(screen.getAllByText(/730,01/).length).toBeGreaterThan(0)
})

it('unavailable storage blocks writes while preserving read-only order details', async () => {
  vi.stubGlobal('sessionStorage', {
    getItem: () => {
      throw new Error('Storage unavailable')
    },
    clear: () => {},
  })
  show()
  await screen.findByText(
    'Operation storage is unavailable. Do not submit a new payment operation.'
  )
  expect(
    await screen.findByRole('button', { name: 'Create purchase quote' })
  ).toBeDisabled()
  await userEvent.click(await screen.findByRole('button', { name: 'BUY-001' }))
  expect(
    await screen.findByRole('button', { name: 'Confirm bank receipt' })
  ).toBeDisabled()
  expect(writes).toHaveLength(0)
})
it('ordinary users cannot read finance metadata or open financial forms', async () => {
  useAuthStore.getState().auth.setUser({ id: 9, username: 'ordinary', role: 1 })
  show()
  expect(await screen.findByText('Permission denied')).toBeVisible()
  expect(
    screen.queryByRole('button', { name: 'Create purchase quote' })
  ).not.toBeInTheDocument()
  expect(writes).toHaveLength(0)
})
it('disabled purchases show the closed state instead of an empty successful list', async () => {
  api.defaults.adapter = async (config) => {
    throw new AxiosError('disabled', 'ERR_BAD_REQUEST', config, undefined, {
      config,
      status: 404,
      data: null,
      statusText: 'Not Found',
      headers: {},
    })
  }
  show()
  expect(
    await screen.findByText('Enterprise purchases are disabled.')
  ).toBeVisible()
  expect(
    screen.queryByText('No enterprise purchases yet.')
  ).not.toBeInTheDocument()
  expect(writes).toHaveLength(0)
})

it('a definitive first rejection permits correction without discarding an unknown earlier attempt', async () => {
  const adapter = api.defaults.adapter
  if (typeof adapter !== 'function') throw new Error('Fixture adapter required')
  api.defaults.adapter = async (config) => {
    if (config.method === 'post' && config.url?.endsWith('/confirm')) {
      throw new AxiosError('rejected', 'ERR_BAD_REQUEST', config, undefined, {
        config,
        status: 400,
        statusText: 'Bad Request',
        headers: {},
        data: { success: false },
      })
    }
    return adapter(config)
  }
  show()
  await openOrder()
  await prepare()
  await approve()
  await verify()
  await screen.findByText('Operation failed')
  expect(sessionStorage.length).toBe(0)
  expect(
    await screen.findByRole('button', { name: 'Confirm bank receipt' })
  ).toBeEnabled()
})
