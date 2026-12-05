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
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError, type AxiosAdapter } from 'axios'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { statusQueryOptions } from '@/lib/status-query'
import { useAuthStore } from '@/stores/auth-store'

import { InvitationManagement } from '..'
import { InvitationDetailDialog } from '../detail-dialog'
import { IssueInvitationDialog } from '../issue-dialog'

const originalAdapter = api.defaults.adapter
const clients: QueryClient[] = []
const invite = {
  id: 'a'.repeat(32),
  email: 'buyer@example.invalid',
  source_id: 'sales',
  customer_kind: 'small_b',
  approval_ref: 'APP-1',
  expires_at: 2000000000,
  used_by: 0,
}
const code = `smi_${'C'.repeat(43)}`

it('invitation detail exposes the public ID for matching an uncertain issuance without returning its code', async () => {
  api.defaults.adapter = async (config) => ({
    data: { success: true, data: { invite, state: 'available', events: [] } },
    status: 200,
    statusText: 'OK',
    headers: {},
    config,
  })
  renderFeature(<InvitationDetailDialog id={invite.id} onClose={() => {}} />)
  expect(await screen.findByText(invite.id, { exact: true })).toBeVisible()
  expect(screen.queryByText(code)).not.toBeInTheDocument()
})
beforeEach(() => {
  useAuthStore.getState().auth.setBundle({
    access_token: 'fixture-admin',
    token_type: 'Bearer',
    access_expires_at: 9999999999,
    user: { id: 1, username: 'admin', role: 100 },
    session: {
      sid: 'fixture-session',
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

function renderFeature(child: React.ReactNode) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  clients.push(client)
  client.setQueryData<Record<string, unknown>>(statusQueryOptions.queryKey, {
    referral_registration_enabled: false,
  })
  return {
    client,
    ...render(
      <QueryClientProvider client={client}>{child}</QueryClientProvider>
    ),
  }
}

it('a failed issue retry keeps the operation key and never caches the returned verifier', async () => {
  const operations: string[] = []
  let attempts = 0
  api.defaults.adapter = async (config) => {
    operations.push(String(config.headers.get('Idempotency-Key')))
    attempts++
    if (attempts === 1) throw new AxiosError('uncertain', 'ERR_NETWORK', config)
    return {
      data: {
        success: true,
        data: { invite, code, state: 'available', activation_available: false },
      },
      status: 201,
      statusText: 'Created',
      headers: {},
      config,
    }
  }
  const onClose = vi.fn()
  const { client, unmount } = renderFeature(
    <IssueInvitationDialog onClose={onClose} />
  )
  await userEvent.type(screen.getByLabelText('Email'), invite.email)
  await userEvent.type(screen.getByLabelText('Source ID'), invite.source_id)
  await userEvent.type(
    screen.getByLabelText('Approval reference'),
    invite.approval_ref
  )
  await userEvent.click(
    screen.getByRole('button', {
      name: 'Issue account invitation',
    })
  )
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'Check the account or invitation before retrying.'
  )
  expect(screen.getByLabelText('Email')).toBeDisabled()
  await userEvent.click(screen.getByRole('button', { name: 'Retry' }))
  expect(await screen.findByText(code)).toBeVisible()
  expect(operations).toHaveLength(2)
  expect(operations[0]).toMatch(/^[a-f0-9]{32}$/)
  expect(operations[1]).toBe(operations[0])
  expect(
    screen.queryByRole('button', { name: 'Copy activation link' })
  ).not.toBeInTheDocument()
  expect(
    JSON.stringify(
      client
        .getMutationCache()
        .getAll()
        .map((row) => row.state)
    )
  ).not.toContain(code)
  unmount()
  expect(screen.queryByText(code)).not.toBeInTheDocument()
})

it('an idempotent issue response has no verifier and explains revoke-and-reissue recovery', async () => {
  api.defaults.adapter = async (config) => ({
    data: {
      success: true,
      data: {
        invite,
        code: '',
        state: 'available',
        activation_available: true,
      },
    },
    status: 200,
    statusText: 'OK',
    headers: {},
    config,
  })
  renderFeature(<IssueInvitationDialog onClose={() => {}} />)
  await userEvent.type(screen.getByLabelText('Email'), invite.email)
  await userEvent.type(screen.getByLabelText('Source ID'), invite.source_id)
  await userEvent.type(
    screen.getByLabelText('Approval reference'),
    invite.approval_ref
  )
  await userEvent.click(
    screen.getByRole('button', {
      name: 'Issue account invitation',
    })
  )
  expect(await screen.findByRole('status')).toHaveTextContent(
    'This invitation already exists. Its code cannot be retrieved.'
  )
  expect(
    screen.queryByRole('button', { name: 'Copy invitation code' })
  ).not.toBeInTheDocument()
})

it('list filtering resets pagination and revocation requires explicit confirmation', async () => {
  const requests: string[] = []
  api.defaults.adapter = vi.fn<AxiosAdapter>(async (config) => {
    requests.push(`${config.method ?? ''} ${config.url}`)
    let data: unknown = { items: [{ invite, state: 'available' }], total: 21 }
    if (config.url?.endsWith('/revoke')) data = { invite, state: 'revoked' }
    return {
      data: { success: true, data },
      status: 200,
      statusText: 'OK',
      headers: {},
      config,
    }
  })
  renderFeature(<InvitationManagement />)
  await screen.findByText(invite.email)
  await userEvent.click(screen.getByRole('button', { name: 'Go to next page' }))
  await waitFor(() => expect(api.defaults.adapter).toHaveBeenCalledTimes(2))
  await userEvent.type(screen.getByLabelText('Source ID'), 'sales')
  fireEvent.submit(
    screen
      .getByRole('button', { name: 'Filter' })
      .closest('form') as HTMLFormElement
  )
  await waitFor(() => expect(api.defaults.adapter).toHaveBeenCalledTimes(3))
  const calls = vi.mocked(api.defaults.adapter as AxiosAdapter).mock.calls
  expect(calls[2][0].params).toMatchObject({ p: 1, source_id: 'sales' })
  await userEvent.click(
    screen.getByRole('button', { name: `Revoke: ${invite.email}` })
  )
  expect(requests.filter((x) => x.includes('/revoke'))).toHaveLength(0)
  await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
  expect(requests.filter((x) => x.includes('/revoke'))).toHaveLength(0)
  await userEvent.click(
    screen.getByRole('button', { name: `Revoke: ${invite.email}` })
  )
  await userEvent.click(screen.getByRole('button', { name: 'Revoke' }))
  await waitFor(() =>
    expect(requests.filter((x) => x.includes('/revoke'))).toHaveLength(1)
  )
})

it('a closed invitation API shows an unavailable state instead of an empty list or enabled issue action', async () => {
  api.defaults.adapter = async (config) => {
    throw new AxiosError('closed', 'ERR_BAD_REQUEST', config, undefined, {
      data: {},
      status: 404,
      statusText: 'Not Found',
      headers: {},
      config,
    })
  }
  renderFeature(<InvitationManagement />)
  expect(
    await screen.findByText(
      'Account entry is not available. Please contact the administrator.'
    )
  ).toBeVisible()
  expect(
    screen.getByRole('button', { name: 'Issue account invitation' })
  ).toBeDisabled()
  expect(screen.queryByText('No invitations found')).not.toBeInTheDocument()
})

it('referral mode offers enterprise invitations and directs small businesses to approved channels', async () => {
  const client = new QueryClient()
  clients.push(client)
  client.setQueryData<Record<string, unknown>>(statusQueryOptions.queryKey, {
    referral_registration_enabled: true,
  })
  render(
    <QueryClientProvider client={client}>
      <IssueInvitationDialog onClose={() => {}} />
    </QueryClientProvider>
  )
  expect(screen.getByLabelText('Customer type')).toHaveValue('enterprise')
  expect(
    screen.queryByRole('option', { name: 'Small business' })
  ).not.toBeInTheDocument()
})

it.each(['list', 'detail'] as const)(
  'invitation %s recovers an expired access token through native refresh',
  async (view) => {
    let reads = 0
    const fresh = {
      access_token: 'fresh-fixture-access',
      token_type: 'Bearer',
      access_expires_at: 9999999999,
      user: useAuthStore.getState().auth.user,
      session: useAuthStore.getState().auth.session,
    }
    const refresh = vi.spyOn(XMLHttpRequest.prototype, 'open')
    vi.spyOn(XMLHttpRequest.prototype, 'send').mockImplementation(function (
      this: XMLHttpRequest
    ) {
      Object.defineProperties(this, {
        status: { value: 200, configurable: true },
        statusText: { value: 'OK', configurable: true },
        responseText: {
          value: JSON.stringify({ success: true, data: fresh }),
          configurable: true,
        },
        readyState: { value: 4, configurable: true },
      })
      this.onloadend?.(new ProgressEvent('loadend'))
    })
    api.defaults.adapter = async (config) => {
      reads++
      if (reads === 1) {
        throw new AxiosError('expired', 'ERR_BAD_REQUEST', config, undefined, {
          data: { success: false },
          status: 401,
          statusText: 'Unauthorized',
          headers: {},
          config,
        })
      }
      expect(config.headers.get('Authorization')).toBe(
        'Bearer fresh-fixture-access'
      )
      const data =
        view === 'detail'
          ? { invite, state: 'available', events: [] }
          : { items: [{ invite, state: 'available' }], total: 1 }
      return {
        data: { success: true, data },
        status: 200,
        statusText: 'OK',
        headers: {},
        config,
      }
    }
    const { client } = renderFeature(
      view === 'detail' ? (
        <InvitationDetailDialog id={invite.id} onClose={() => {}} />
      ) : (
        <InvitationManagement />
      )
    )
    client.setQueryData<Record<string, unknown>>(statusQueryOptions.queryKey, {
      referral_registration_enabled: false,
    })
    expect(
      await screen.findByText(view === 'detail' ? invite.id : invite.email, {
        exact: true,
      })
    ).toBeVisible()
    expect(refresh).toHaveBeenCalledTimes(1)
    expect(refresh.mock.calls[0][1]).toBe('/api/user/auth/refresh')
    expect(reads).toBe(2)
  }
)

it('copy instructions includes the bound recipient, deadline, private link and email verification steps', async () => {
  const user = userEvent.setup()
  const write = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
  api.defaults.adapter = async (config) => ({
    data: {
      success: true,
      data: {
        invite: { ...invite, customer_kind: 'enterprise' },
        code,
        state: 'available',
        activation_available: true,
      },
    },
    status: 201,
    statusText: 'Created',
    headers: {},
    config,
  })
  renderFeature(<IssueInvitationDialog onClose={() => {}} />)
  await user.type(screen.getByLabelText('Email'), invite.email)
  await user.type(screen.getByLabelText('Source ID'), invite.source_id)
  await user.type(
    screen.getByLabelText('Approval reference'),
    invite.approval_ref
  )
  await user.click(
    screen.getByRole('button', { name: 'Issue account invitation' })
  )
  expect(
    await screen.findByText(
      'Invitation created. No email has been sent. Copy the instructions and send them to the recipient.'
    )
  ).toBeVisible()
  expect(screen.getByText(/Expiration time/)).toBeVisible()
  await user.click(
    screen.getByRole('button', { name: 'Copy invitation instructions' })
  )
  await waitFor(() => expect(write).toHaveBeenCalledOnce())
  const text = write.mock.calls[0][0]
  expect(text).toContain(invite.email)
  expect(text).toContain('/activate#invite=' + code)
  expect(text).toContain('Activate before:')
  expect(text).toContain('latest email within 10 minutes')
  expect(text).toContain('used once. Keep it private.')
})
