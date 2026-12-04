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
import { AxiosError } from 'axios'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { formatQuota } from '@/lib/format'
import { useAuthStore } from '@/stores/auth-store'

import { Referrals } from '..'
import { ReferralPanel } from '../panel'

const mocks = vi.hoisted(() => ({ request: vi.fn(), verify: vi.fn() }))
vi.mock('@/features/auth/onboarding/api', () => ({
  onboardingRequest: mocks.request,
}))
vi.mock('@/features/auth/secure-verification', () => ({
  useSecureVerification: () => ({
    requestVerification: mocks.verify,
    isActive: false,
    dialogProps: {},
  }),
  SecureVerificationDialog: () => null,
}))
const clients: QueryClient[] = []
const originalAdapter = api.defaults.adapter
const overview = {
  enabled: false,
  code: '',
  total: 0,
  items: [],
  registration_enabled: true,
}
beforeEach(() => {
  useAuthStore.getState().auth.setUser({ id: 1, username: 'root', role: 100 })
  mocks.request.mockReset()
  mocks.verify.mockReset()
  mocks.request.mockResolvedValue(overview)
})
afterEach(() => {
  cleanup()
  api.defaults.adapter = originalAdapter
  clients.forEach((c) => c.clear())
  clients.length = 0
  useAuthStore.getState().auth.reset('complete')
})
function show(managed = false) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  clients.push(client)
  return render(
    <QueryClientProvider client={client}>
      <ReferralPanel {...(managed ? { userId: 2, username: 'channel' } : {})} />
    </QueryClientProvider>
  )
}
it('an unapproved customer sees no usable code and cannot grant themselves referral access', async () => {
  show()
  expect(await screen.findByText('Referral access disabled')).toBeVisible()
  expect(screen.queryByLabelText('Referral link')).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: 'Grant referral access' })
  ).not.toBeInTheDocument()
  expect(mocks.request).toHaveBeenCalledWith(
    '/api/referrals/self',
    expect.objectContaining({ authenticatedRead: true })
  )
})
it('a channel can copy its reusable link and see registrations without exposing customer emails', async () => {
  mocks.request.mockResolvedValue({
    ...overview,
    enabled: true,
    code: 'a'.repeat(32),
    total: 1,
    items: [
      {
        id: 1,
        masked_email: 'c***@e***.invalid',
        earned_quota: 0,
        created_at: 1730000000,
      },
    ],
  })
  show()
  expect(await screen.findByLabelText('Referral link')).toHaveValue(
    `${window.location.origin}/activate#referral=${'a'.repeat(32)}`
  )
  expect(screen.getByLabelText('Referral code')).toHaveValue('a'.repeat(32))
  expect(screen.getByText(/c\*\*\*@e\*\*\*\.invalid/)).toBeVisible()
  expect(screen.queryByText(/User ID #/)).not.toBeInTheDocument()
})
it('granting access sends a proof bound to the selected user and never writes when verification is cancelled', async () => {
  mocks.verify
    .mockResolvedValueOnce(null)
    .mockResolvedValueOnce({ proof_token: 'bound-proof' })
  show(true)
  await userEvent.click(
    await screen.findByRole('button', { name: 'Grant referral access' })
  )
  expect(
    mocks.request.mock.calls.some((c) => c[0] === '/api/referrals/permission')
  ).toBe(false)
  await userEvent.click(
    screen.getByRole('button', { name: 'Grant referral access' })
  )
  await waitFor(() =>
    expect(mocks.request).toHaveBeenCalledWith(
      '/api/referrals/permission',
      expect.objectContaining({
        admin: true,
        body: { user_id: 2, action: 'grant_referral', rebate_bps: 200 },
        proof: 'bound-proof',
      })
    )
  )
  expect(mocks.verify).toHaveBeenCalledWith(
    expect.objectContaining({
      scope: 'admin.user.manage',
      context: { user_id: 2, action: 'grant_referral', rebate_bps: 200 },
    })
  )
})

it('rate edits validate percentage precision and bind the chosen rate into native verification', async () => {
  mocks.request.mockResolvedValue({
    ...overview,
    enabled: true,
    rebate_bps: 200,
  })
  mocks.verify.mockResolvedValue({ proof_token: 'bound-rate' })
  show(true)
  const input = await screen.findByLabelText('Reward rate (%)')
  await userEvent.clear(input)
  await userEvent.type(input, '2.345')
  await userEvent.click(
    screen.getByRole('button', { name: 'Update reward rate' })
  )
  expect(mocks.verify).not.toHaveBeenCalled()
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'Enter a percentage from 0 to 100 with up to two decimal places.'
  )
  await userEvent.clear(input)
  await userEvent.type(input, '3.5')
  await userEvent.click(
    screen.getByRole('button', { name: 'Update reward rate' })
  )
  await waitFor(() =>
    expect(mocks.request).toHaveBeenCalledWith(
      '/api/referrals/permission',
      expect.objectContaining({
        body: { user_id: 2, action: 'set_referral_rate', rebate_bps: 350 },
        proof: 'bound-rate',
      })
    )
  )
})

it('the personal page identifies customers only by masked email and shows their lifetime earned rewards', async () => {
  mocks.request.mockResolvedValue({
    ...overview,
    enabled: true,
    code: 'Overview1234',
    rebate_bps: 1000,
    available_quota: 0,
    history_quota: 4000,
    rewards_enabled: true,
    items: [
      {
        id: 1,
        masked_email: '1***@q***.com',
        earned_quota: 4000,
        created_at: 1730000000,
      },
    ],
    settlements: [
      {
        id: 2,
        kind: 'earn',
        masked_email: '1***@q***.com',
        credited_quota: 40000,
        rate_bps: 1000,
        quota: 1500,
        created_at: 1730000000,
      },
      {
        id: 3,
        kind: 'transfer',
        masked_email: '',
        credited_quota: 0,
        rate_bps: 0,
        quota: 4000,
        created_at: 1730000001,
      },
    ],
    settlement_total: 2,
    total: 1,
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  clients.push(client)
  render(
    <QueryClientProvider client={client}>
      <Referrals />
    </QueryClientProvider>
  )
  expect(await screen.findByText('1***@q***.com')).toBeVisible()
  const customerRow = screen.getByText('1***@q***.com').closest('tr')
  expect(customerRow).toHaveTextContent(formatQuota(4000))
  expect(screen.queryByText('User ID')).not.toBeInTheDocument()
  expect(screen.queryByText('Username')).not.toBeInTheDocument()
  expect(screen.queryByText('#undefined')).not.toBeInTheDocument()
  expect(screen.getByText('10%')).toBeVisible()
  expect(
    screen.getByRole('columnheader', { name: 'Earned Rewards' })
  ).toBeVisible()
  expect(screen.getByText('No rewards available to transfer.')).toBeVisible()
  expect(
    screen.getByRole('button', { name: 'Transfer to Balance' })
  ).toBeDisabled()
  await userEvent.click(screen.getByRole('tab', { name: 'Reward history' }))
  const table = screen.getByRole('table')
  expect(within(table).getByText('1***@q***.com')).toBeVisible()
  expect(within(table).queryByText('User ID')).not.toBeInTheDocument()
  expect(within(table).queryByText('#undefined')).not.toBeInTheDocument()
  expect(within(table).getAllByRole('row')[2]).not.toHaveTextContent(
    '1***@q***.com'
  )
})

it('missing customer email displays a neutral placeholder and pagination reads a fresh server page', async () => {
  mocks.request.mockResolvedValue({
    ...overview,
    enabled: true,
    code: 'Overview1234',
    total: 11,
    items: [
      { id: 1, masked_email: '', earned_quota: 0, created_at: 1730000000 },
    ],
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  clients.push(client)
  render(
    <QueryClientProvider client={client}>
      <Referrals />
    </QueryClientProvider>
  )
  expect(
    await screen.findByRole('columnheader', { name: 'Email' })
  ).toBeVisible()
  expect(within(screen.getByRole('table')).getByText('—')).toBeVisible()
  await userEvent.click(screen.getByRole('button', { name: 'Next' }))
  await waitFor(() =>
    expect(mocks.request).toHaveBeenCalledWith(
      '/api/referrals/self',
      expect.objectContaining({ params: { p: 2, page_size: 10 } })
    )
  )
})

it.each(['network', 'rejected'] as const)(
  'the native transfer dialog can recover from a %s outcome',
  async (outcome) => {
    useAuthStore.getState().auth.setBundle({
      access_token: 'isolated-referral-session',
      token_type: 'Bearer',
      access_expires_at: 2000000000,
      user: { id: 1, username: 'root', role: 100 },
      session: {
        sid: 'referral-unit-session',
        current: true,
        login_method: 'password',
        ip: '',
        user_agent: '',
        created_at: 1,
        last_active_at: 1,
        expires_at: 2000000000,
      },
    })
    mocks.request.mockResolvedValue({
      ...overview,
      enabled: true,
      code: 'a'.repeat(32),
      rebate_bps: 200,
      available_quota: 1000000,
      history_quota: 1000000,
      rewards_enabled: true,
      settlements: [],
      settlement_total: 0,
    })
    const bodies: { quota: number; operation_id: string }[] = []
    api.defaults.adapter = async (config) => {
      if (config.url === '/api/user/aff_transfer') {
        bodies.push(JSON.parse(config.data))
        expect(config.skipAuthRefresh).toBe(true)
        expect(config.singleUseAuthorization).toBe(true)
        if (bodies.length === 1 && outcome === 'network') {
          throw new AxiosError('uncertain transfer', 'ERR_NETWORK', config)
        }
        if (bodies.length === 1 && outcome === 'rejected') {
          return {
            config,
            status: 200,
            statusText: 'OK',
            headers: {},
            data: {
              success: false,
              message: 'Invitation quota is insufficient!',
            },
          }
        }
      }
      return {
        config,
        status: 200,
        statusText: 'OK',
        headers: {},
        data: { success: true, data: { payment_compliance_confirmed: true } },
      }
    }
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    clients.push(client)
    render(
      <QueryClientProvider client={client}>
        <Referrals />
      </QueryClientProvider>
    )
    expect(await screen.findByLabelText('Referral code')).toHaveValue(
      'a'.repeat(32)
    )
    expect(screen.getByText('2%')).toBeVisible()
    const open = screen.getByRole('button', {
      name: 'Transfer to Balance',
    })
    await waitFor(() => expect(open).toBeEnabled())
    await userEvent.click(open)
    await userEvent.click(
      await screen.findByRole('button', { name: 'Transfer' })
    )
    await waitFor(() => expect(bodies).toHaveLength(1))
    if (outcome === 'rejected') {
      const amount = screen.getByRole('spinbutton', { name: 'Transfer Amount' })
      await userEvent.clear(amount)
      await userEvent.type(amount, '2')
    }
    await userEvent.click(screen.getByRole('button', { name: 'Transfer' }))
    await waitFor(() => expect(bodies).toHaveLength(2))
    if (outcome === 'network') {
      expect(bodies[1]).toEqual(bodies[0])
    } else {
      expect(bodies[1].quota).toBe(1000000)
      expect(bodies[1].operation_id).not.toBe(bodies[0].operation_id)
    }
    expect(bodies[0].operation_id).toMatch(/^[a-f0-9]{32}$/)
    expect(bodies[0].quota).toBe(500000)
    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    )
  }
)
