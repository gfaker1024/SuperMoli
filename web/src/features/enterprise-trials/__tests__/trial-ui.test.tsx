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
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError } from 'axios'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import en from '@/i18n/locales/en.json'
import fr from '@/i18n/locales/fr.json'
import ja from '@/i18n/locales/ja.json'
import ru from '@/i18n/locales/ru.json'
import viLocale from '@/i18n/locales/vi.json'
import zhTW from '@/i18n/locales/zh-TW.json'
import zh from '@/i18n/locales/zh.json'
import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { EnterpriseTrialDialog } from '../admin-dialog'
import type { TrialOverview } from '../api'
import { EnterpriseTrialCard } from '../customer-card'
import { TrialActionForm } from '../trial-action-form'
import { TrialStatusDetails } from '../trial-status'

const verification = vi.hoisted(() => ({ request: vi.fn() }))
vi.mock('@/features/auth/secure-verification', () => ({
  useSecureVerification: () => ({
    requestVerification: verification.request,
    dialogProps: {},
  }),
  SecureVerificationDialog: () => null,
}))
const originalAdapter = api.defaults.adapter
const clients: QueryClient[] = []
const pending: TrialOverview = {
  state: 'pending',
  expires_at: 2000000000,
  amount_total: 0,
  amount_used: 0,
  amount_remaining: 0,
  models: [],
  group: '',
  invite_id: 'a'.repeat(32),
  customer_ref: '',
  conversion_ref: '',
  grant_ready: true,
  convert_ready: false,
  grant_amount: 50000,
  grant_models: ['fixture-text'],
  formal_group: 'default',
}
beforeEach(() => {
  verification.request
    .mockReset()
    .mockResolvedValue({ proof_token: 'fixture-conversion-proof' })
  useAuthStore.getState().auth.setBundle({
    access_token: 'fixture-session',
    token_type: 'Bearer',
    access_expires_at: 9999999999,
    user: { id: 1, username: 'fixture', role: 100 },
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
})
afterEach(() => {
  api.defaults.adapter = originalAdapter
  clients.forEach((client) => client.clear())
  clients.length = 0
  useAuthStore.getState().auth.reset('complete')
  vi.restoreAllMocks()
})
function show(child: React.ReactNode) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  clients.push(client)
  return render(
    <QueryClientProvider client={client}>{child}</QueryClientProvider>
  )
}
async function confirmGrant() {
  await userEvent.click(
    screen.getByRole('button', { name: 'Grant enterprise trial' })
  )
  expect(await screen.findByRole('alertdialog')).toBeVisible()
  await userEvent.click(screen.getByRole('button', { name: 'Confirm' }))
}
it('a lost grant response is reconciled before retry and reuses the same operation if not committed', async () => {
  const calls: string[] = []
  const operations: string[] = []
  let posts = 0
  api.defaults.adapter = async (config) => {
    calls.push(config.method ?? '')
    if (config.method === 'post') {
      operations.push(String(config.headers.get('Idempotency-Key')))
      posts++
      if (posts === 1) throw new AxiosError('lost', 'ERR_NETWORK', config)
    }
    return {
      data: { success: true, data: pending },
      status: 200,
      statusText: 'OK',
      headers: {},
      config,
    }
  }
  const done = vi.fn()
  show(
    <TrialActionForm
      userId={9}
      overview={pending}
      onComplete={done}
      onBusy={() => {}}
    />
  )
  await userEvent.type(
    screen.getByLabelText('Enterprise reference'),
    'company-one'
  )
  await confirmGrant()
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'Check status before retrying.'
  )
  expect(screen.getByLabelText('Enterprise reference')).toBeDisabled()
  await userEvent.click(
    screen.getByRole('button', { name: 'Check status and retry' })
  )
  await userEvent.click(await screen.findByRole('button', { name: 'Confirm' }))
  await waitFor(() => expect(done).toHaveBeenCalledOnce())
  expect(calls).toEqual(['post', 'get', 'post'])
  expect(operations[0]).toMatch(/^[a-f0-9]{32}$/)
  expect(operations[1]).toBe(operations[0])
  expect(await screen.findByRole('status')).toHaveTextContent(
    'Operation completed.'
  )
})
it('a committed grant with a lost response is recognized by matching enterprise and invite without a second POST', async () => {
  let posts = 0
  api.defaults.adapter = async (config) => {
    if (config.method === 'post') {
      posts++
      throw new AxiosError('lost', 'ERR_NETWORK', config)
    }
    return {
      data: {
        success: true,
        data: { ...pending, state: 'active', customer_ref: 'company-one' },
      },
      status: 200,
      statusText: 'OK',
      headers: {},
      config,
    }
  }
  const done = vi.fn()
  show(
    <TrialActionForm
      userId={9}
      overview={pending}
      onComplete={done}
      onBusy={() => {}}
    />
  )
  await userEvent.type(
    screen.getByLabelText('Enterprise reference'),
    'company-one'
  )
  await confirmGrant()
  await screen.findByRole('alert')
  await userEvent.click(
    screen.getByRole('button', { name: 'Check status and retry' })
  )
  await userEvent.click(await screen.findByRole('button', { name: 'Confirm' }))
  await waitFor(() => expect(done).toHaveBeenCalledOnce())
  expect(posts).toBe(1)
})
it('unready configuration shows a reason and no grant or conversion control', () => {
  show(
    <TrialActionForm
      userId={9}
      overview={{ ...pending, grant_ready: false }}
      onComplete={() => {}}
      onBusy={() => {}}
    />
  )
  expect(screen.getByRole('alert')).toHaveTextContent('not ready')
  expect(screen.queryByRole('button')).not.toBeInTheDocument()
})
it('an invalid enterprise reference does not open confirmation or send a request', async () => {
  const adapter = vi.fn()
  api.defaults.adapter = adapter
  show(
    <TrialActionForm
      userId={9}
      overview={pending}
      onComplete={() => {}}
      onBusy={() => {}}
    />
  )
  await userEvent.type(
    screen.getByLabelText('Enterprise reference'),
    'INVALID company'
  )
  await userEvent.click(
    screen.getByRole('button', { name: 'Grant enterprise trial' })
  )
  expect(await screen.findByText('Invalid parameters')).toBeVisible()
  expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  expect(adapter).not.toHaveBeenCalled()
})
it('formal conversion requires confirmation of lost trial remainder and keeps the dialog open on denied receipt', async () => {
  api.defaults.adapter = async (config) => {
    throw new AxiosError('denied', 'ERR_BAD_REQUEST', config, undefined, {
      data: {},
      status: 403,
      statusText: 'Forbidden',
      headers: {},
      config,
    })
  }
  const done = vi.fn()
  show(
    <TrialActionForm
      userId={9}
      overview={{
        ...pending,
        state: 'active',
        customer_ref: 'company-one',
        convert_ready: true,
      }}
      onComplete={done}
      onBusy={() => {}}
    />
  )
  await userEvent.type(
    screen.getByLabelText('Successful top-up order'),
    'NOT-PAID'
  )
  await userEvent.click(
    screen.getByRole('button', { name: 'Convert to formal' })
  )
  expect(await screen.findByRole('alertdialog')).toHaveTextContent(
    'Unused trial quota will not be transferred'
  )
  await userEvent.click(screen.getByRole('button', { name: 'Confirm' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('Access denied')
  expect(done).not.toHaveBeenCalled()
})
it.each([
  ['pending', 'Awaiting trial grant'],
  ['active', 'Trial active'],
  ['expired', 'Trial expired'],
  ['exhausted', 'Trial quota exhausted'],
  ['blocked', 'Trial unavailable'],
  ['formal', 'Formal enterprise account'],
] as const)(
  'the %s customer state shows its server-provided state without an editable balance',
  (state, label) => {
    show(
      <TrialStatusDetails
        status={{
          ...pending,
          state,
          amount_total: 50000,
          amount_remaining: 12000,
          models: [`fixture-text-${'x'.repeat(256)}`],
        }}
      />
    )
    expect(screen.getByText(label, { exact: true })).toBeVisible()
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument()
    if (state === 'formal') {
      expect(screen.getByText(/Trial ended/)).toBeVisible()
    } else {
      expect(
        screen.getByText(
          'Trial quota is separate from wallet balance and is not transferred on conversion.'
        )
      ).toBeVisible()
    }
  }
)
it('the default-closed customer endpoint hides only the trial card', async () => {
  api.defaults.adapter = async (config) => {
    throw new AxiosError('off', 'ERR_BAD_REQUEST', config, undefined, {
      data: {},
      status: 404,
      statusText: 'Not Found',
      headers: {},
      config,
    })
  }
  const result = show(<EnterpriseTrialCard />)
  await waitFor(() => expect(result.container).toBeEmptyDOMElement())
})
it('a customer status read failure remains visible and can be retried', async () => {
  let attempts = 0
  api.defaults.adapter = async (config) => {
    attempts++
    if (attempts === 1) throw new AxiosError('offline', 'ERR_NETWORK', config)
    return {
      data: { success: true, data: { ...pending, state: 'active' } },
      status: 200,
      statusText: 'OK',
      headers: {},
      config,
    }
  }
  show(<EnterpriseTrialCard />)
  await userEvent.click(await screen.findByRole('button', { name: 'Retry' }))
  expect(await screen.findByText('Trial active', { exact: true })).toBeVisible()
})
it('an administrator permission error cannot expose grant controls', async () => {
  api.defaults.adapter = async (config) => {
    throw new AxiosError('denied', 'ERR_BAD_REQUEST', config, undefined, {
      data: {},
      status: 403,
      statusText: 'Forbidden',
      headers: {},
      config,
    })
  }
  show(
    <EnterpriseTrialDialog userId={9} username='fixture' onClose={() => {}} />
  )
  expect(await screen.findByText('Access denied')).toBeVisible()
  expect(
    screen.queryByRole('button', { name: 'Grant enterprise trial' })
  ).not.toBeInTheDocument()
})

it('keyboard submission opens confirmation and Escape cancels without a request', async () => {
  const adapter = vi.fn()
  api.defaults.adapter = adapter
  show(
    <TrialActionForm
      userId={9}
      overview={pending}
      onComplete={() => {}}
      onBusy={() => {}}
    />
  )
  await userEvent.click(screen.getByLabelText('Enterprise reference'))
  await userEvent.keyboard('company-keyboard{Enter}')
  expect(await screen.findByRole('alertdialog')).toBeVisible()
  await userEvent.keyboard('{Escape}')
  await waitFor(() =>
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  )
  expect(adapter).not.toHaveBeenCalled()
})
it('a non-enterprise customer result hides the trial card without changing native wallet data', async () => {
  api.defaults.adapter = async (config) => ({
    data: { success: true, data: { ...pending, state: 'none' } },
    status: 200,
    statusText: 'OK',
    headers: {},
    config,
  })
  const result = show(<EnterpriseTrialCard />)
  await waitFor(() => expect(result.container).toBeEmptyDOMElement())
})
it('all seven trial translations render and changing language updates the status immediately', async () => {
  const resources = { en, zh, 'zh-TW': zhTW, fr, ja, ru, vi: viLocale }
  const instance = createInstance()
  await instance.init({ lng: 'en', fallbackLng: 'en', resources })
  render(
    <I18nextProvider i18n={instance}>
      <TrialStatusDetails status={{ ...pending, state: 'active' }} />
    </I18nextProvider>
  )
  for (const [locale, resource] of Object.entries(resources)) {
    await instance.changeLanguage(locale)
    expect(
      await screen.findByText(resource.translation['Trial active'], {
        exact: true,
      })
    ).toBeVisible()
    expect(
      screen.getByText(
        resource.translation[
          'Trial quota is separate from wallet balance and is not transferred on conversion.'
        ]
      )
    ).toBeVisible()
  }
})

it('a failed refetch after a non-enterprise result displays the error instead of hiding behind cached none', async () => {
  let requests = 0
  api.defaults.adapter = async (config) => {
    requests++
    if (requests > 1) throw new AxiosError('offline', 'ERR_NETWORK', config)
    return {
      data: { success: true, data: { ...pending, state: 'none' } },
      status: 200,
      statusText: 'OK',
      headers: {},
      config,
    }
  }
  const result = show(<EnterpriseTrialCard />)
  await waitFor(() => expect(result.container).toBeEmptyDOMElement())
  await clients[0].refetchQueries({ queryKey: ['enterprise-trial', 'self', 1] })
  expect(await screen.findByRole('button', { name: 'Retry' })).toBeVisible()
  expect(
    screen.getByText('Check the account or invitation before retrying.')
  ).toBeVisible()
})

it('cancelling conversion reauthentication sends no conversion request', async () => {
  verification.request.mockResolvedValueOnce(null)
  const adapter = vi.fn()
  api.defaults.adapter = adapter
  show(
    <TrialActionForm
      userId={9}
      overview={{
        ...pending,
        state: 'active',
        customer_ref: 'company-one',
        convert_ready: true,
      }}
      onComplete={() => {}}
      onBusy={() => {}}
    />
  )
  await userEvent.type(
    screen.getByLabelText('Successful top-up order'),
    'CONFIRMED-ORDER'
  )
  await userEvent.click(
    screen.getByRole('button', { name: 'Convert to formal' })
  )
  await userEvent.click(screen.getByRole('button', { name: 'Confirm' }))
  await waitFor(() =>
    expect(screen.getByLabelText('Successful top-up order')).toBeEnabled()
  )
  expect(adapter).not.toHaveBeenCalled()
  expect(verification.request).toHaveBeenCalledWith(
    expect.objectContaining({
      scope: 'admin.enterprise_trial.convert',
      context: expect.objectContaining({
        user_id: 9,
        trade_no: 'CONFIRMED-ORDER',
        formal_group: 'default',
      }),
    })
  )
})
