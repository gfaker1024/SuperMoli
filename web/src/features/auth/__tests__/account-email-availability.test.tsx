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
import { act, cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import type { UserProfile } from '@/features/profile/types'
import { AccountBindings } from '@/features/security/components/account-bindings'
import { EmailBindDialog } from '@/features/security/components/dialogs/email-bind-dialog'
import { api } from '@/lib/api'
import { STATUS_QUERY_KEY, STATUS_STORAGE_KEY } from '@/lib/status-query'

import { ForgotPassword } from '../forgot-password'
import { ResetPasswordConfirm } from '../reset-password-confirm'

vi.mock('../auth-layout', () => ({
  AuthLayout: ({ children }: { children: React.ReactNode }) => children,
}))
vi.mock('@/lib/copy-to-clipboard', () => ({
  copyToClipboard: vi.fn().mockResolvedValue(false),
}))
vi.mock('@tanstack/react-router', async (original) => ({
  ...(await original<typeof import('@tanstack/react-router')>()),
  useNavigate: () => vi.fn(),
  Link: ({ to, children }: { to: string; children: React.ReactNode }) => (
    <a href={to}>{children}</a>
  ),
}))
const clients: QueryClient[] = []
beforeEach(() => localStorage.clear())
afterEach(() => {
  cleanup()
  clients.forEach((c) => c.clear())
  clients.length = 0
  vi.restoreAllMocks()
  localStorage.clear()
})
function renderStatus(ui: React.ReactNode, status?: Record<string, unknown>) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  clients.push(client)
  if (status !== undefined) client.setQueryData(STATUS_QUERY_KEY, status)
  render(<QueryClientProvider client={client}>{ui}</QueryClientProvider>)
  return client
}
function accountEntry(kind: string) {
  if (kind === 'password') {
    return <ForgotPassword />
  }
  if (kind === 'reset') {
    return (
      <ResetPasswordConfirm email='user@example.invalid' token='old-token' />
    )
  }
  if (kind === 'binding') {
    return (
      <EmailBindDialog
        open
        onOpenChange={vi.fn()}
        currentEmail='user@example.invalid'
        onSuccess={vi.fn()}
      />
    )
  }
  return (
    <AccountBindings
      profile={{ email: 'user@example.invalid' } as UserProfile}
      onUpdate={vi.fn()}
    />
  )
}
it.each([false, undefined])(
  'does not offer password recovery when capability is %s',
  (enabled) => {
    const get = vi.spyOn(api, 'get')
    renderStatus(accountEntry('password'), { password_reset_enabled: enabled })
    expect(
      screen.queryByRole('button', { name: 'Send reset email' })
    ).not.toBeInTheDocument()
    expect(
      screen.getByText(
        'Password recovery is currently unavailable. Please contact support.'
      )
    ).toBeVisible()
    expect(
      screen.getByRole('link', { name: 'Contact support' })
    ).toHaveAttribute('href', '/about')
    expect(get).not.toHaveBeenCalled()
  }
)
it('preserves the enabled recovery form', () => {
  renderStatus(accountEntry('password'), { password_reset_enabled: true })
  expect(screen.getByRole('button', { name: 'Send reset email' })).toBeVisible()
})
it.each(['reset', 'binding', 'profile'])(
  'blocks unavailable %s without submitting an account change',
  (kind) => {
    const post = vi.spyOn(api, 'post')
    renderStatus(accountEntry(kind), {
      password_reset_enabled: false,
      email_binding_enabled: false,
    })
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument()
    expect(
      screen.getByRole('link', { name: 'Contact support' })
    ).toHaveAttribute('href', '/about')
    if (kind === 'profile') {
      expect(screen.getByText('user@example.invalid')).toBeVisible()
      expect(screen.getByRole('button', { name: 'Change' })).toBeDisabled()
    }
    expect(post).not.toHaveBeenCalled()
  }
)
it.each(['password', 'reset', 'binding', 'profile'])(
  'does not trust persisted enabled status while %s awaits the server',
  async (kind) => {
    localStorage.setItem(
      STATUS_STORAGE_KEY,
      JSON.stringify({
        password_reset_enabled: true,
        email_binding_enabled: true,
      })
    )
    let resolve!: (value: {
      data: { success: boolean; data: Record<string, unknown> }
    }) => void
    const response = new Promise<{
      data: { success: boolean; data: Record<string, unknown> }
    }>((done) => {
      resolve = done
    })
    const get = vi.spyOn(api, 'get').mockReturnValue(response)
    const client = renderStatus(accountEntry(kind))
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Contact support' })).toBeVisible()
    if (kind === 'profile') {
      expect(screen.getByText('user@example.invalid')).toBeVisible()
    }
    await act(async () =>
      resolve({
        data: {
          success: true,
          data: { password_reset_enabled: false, email_binding_enabled: false },
        },
      })
    )
    await waitFor(() =>
      expect(client.getQueryState(STATUS_QUERY_KEY)?.status).toBe('success')
    )
    expect(get).toHaveBeenCalledTimes(1)
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument()
  }
)
it('keeps existing email and support visible if status cannot be loaded', async () => {
  vi.spyOn(api, 'get').mockRejectedValue(new Error('Network unavailable'))
  const client = renderStatus(accountEntry('profile'))
  await waitFor(() =>
    expect(client.getQueryState(STATUS_QUERY_KEY)?.status).toBe('error')
  )
  expect(screen.getByText('user@example.invalid')).toBeVisible()
  expect(screen.getByRole('button', { name: 'Change' })).toBeDisabled()
  expect(screen.getByRole('link', { name: 'Contact support' })).toBeVisible()
})
it('does not erase an enabled binding draft during background status refresh', async () => {
  const user = userEvent.setup()
  const client = renderStatus(accountEntry('binding'), {
    email_binding_enabled: true,
  })
  await user.type(screen.getByLabelText('Email Address'), 'new@example.invalid')
  const get = vi.spyOn(api, 'get').mockReturnValue(new Promise(() => {}))
  act(() => {
    void client.invalidateQueries({ queryKey: STATUS_QUERY_KEY })
  })
  await waitFor(() => expect(get).toHaveBeenCalled())
  expect(screen.getByLabelText('Email Address')).toHaveValue(
    'new@example.invalid'
  )
})
it('retains a completed password reset result if status later fails', async () => {
  const user = userEvent.setup()
  vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: true, data: 'fixture-new-password' },
  })
  const client = renderStatus(accountEntry('reset'), {
    password_reset_enabled: true,
  })
  await user.click(
    screen.getByRole('button', {
      name: /^(Confirm reset password|auth\.resetPasswordConfirm\.confirm)$/,
    })
  )
  expect(await screen.findByDisplayValue('fixture-new-password')).toBeVisible()
  vi.spyOn(api, 'get').mockRejectedValue(new Error('Network unavailable'))
  await act(async () => {
    await client.invalidateQueries({ queryKey: STATUS_QUERY_KEY })
  })
  expect(screen.getByDisplayValue('fixture-new-password')).toBeVisible()
})
