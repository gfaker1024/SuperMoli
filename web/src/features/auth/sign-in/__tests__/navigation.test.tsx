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
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { act, cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it } from 'vitest'

import { ThemeProvider } from '@/context/theme-provider'
import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'
import { useSystemConfigStore } from '@/stores/system-config-store'

import { SignIn } from '..'
import { ActivationPage } from '../../onboarding'

const originalAdapter = api.defaults.adapter
const clients: QueryClient[] = []
let status: Record<string, unknown>
const requests: string[] = []
beforeEach(() => {
  localStorage.clear()
  useAuthStore.getState().auth.reset('complete')
  useSystemConfigStore.setState(useSystemConfigStore.getInitialState())
  status = {
    register_enabled: false,
    onboarding_signup_enabled: true,
    referral_registration_enabled: true,
    password_login_enabled: true,
  }
  requests.length = 0
  api.defaults.adapter = async (config) => {
    requests.push(config.method ?? '')
    if (config.url !== '/api/status') throw new Error('Unexpected API request')
    return {
      data: { success: true, data: status },
      status: 200,
      statusText: 'OK',
      headers: {},
      config,
    }
  }
})
afterEach(() => {
  cleanup()
  api.defaults.adapter = originalAdapter
  clients.forEach((client) => client.clear())
  clients.length = 0
  useAuthStore.getState().auth.reset('complete')
  useSystemConfigStore.setState(useSystemConfigStore.getInitialState())
  localStorage.clear()
})
function renderSignIn() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  clients.push(client)
  const root = createRootRoute()
  const group = createRoute({ getParentRoute: () => root, id: '(auth)' })
  const login = createRoute({
    getParentRoute: () => group,
    path: '/sign-in',
    component: SignIn,
    validateSearch: (search: Record<string, unknown>) => ({
      redirect:
        typeof search.redirect === 'string' ? search.redirect : undefined,
    }),
  })
  const activation = createRoute({
    getParentRoute: () => group,
    path: '/activate',
    component: ActivationPage,
  })
  const router = createRouter({
    routeTree: root.addChildren([group.addChildren([login, activation])]),
    history: createMemoryHistory({ initialEntries: ['/sign-in'] }),
  })
  render(
    <QueryClientProvider client={client}>
      <ThemeProvider>
        <RouterProvider router={router} />
      </ThemeProvider>
    </QueryClientProvider>
  )
}
it('closed free registration still offers approved referral registration through the existing form', async () => {
  const user = userEvent.setup()
  renderSignIn()
  const entry = await screen.findByRole('link', {
    name: 'Have a referral code? Create an account',
  })
  expect(entry).toHaveAttribute('href', '/activate')
  expect(
    screen.queryByRole('link', { name: 'Sign up' })
  ).not.toBeInTheDocument()
  await user.click(entry)
  expect(await screen.findByLabelText('Referral code')).toHaveValue('')
  expect(screen.getByLabelText('Email')).toHaveValue('')
  expect(requests.every((method) => method === 'get')).toBe(true)
})
it.each([
  { onboarding_signup_enabled: true, referral_registration_enabled: false },
  { onboarding_signup_enabled: false, referral_registration_enabled: true },
  {
    onboarding_signup_enabled: true,
    referral_registration_enabled: true,
    self_use_mode_enabled: true,
  },
  {},
])(
  'unavailable or unknown referral capability does not expose the entry: %j',
  async (capabilities) => {
    status = { register_enabled: false, ...capabilities }
    renderSignIn()
    await screen.findByRole('button', { name: 'Sign in' })
    expect(
      screen.queryByRole('link', {
        name: 'Have a referral code? Create an account',
      })
    ).not.toBeInTheDocument()
  }
)
it('native free registration entry is preserved when referral registration is closed', async () => {
  status = { register_enabled: true, referral_registration_enabled: false }
  renderSignIn()
  expect(await screen.findByRole('link', { name: 'Sign up' })).toHaveAttribute(
    'href',
    '/sign-up'
  )
  expect(
    screen.queryByRole('link', {
      name: 'Have a referral code? Create an account',
    })
  ).not.toBeInTheDocument()
})

it('stale cached referral status never exposes the entry before verification or after failure', async () => {
  localStorage.setItem('status', JSON.stringify(status))
  let rejectStatus: (reason: Error) => void = () => {}
  api.defaults.adapter = () =>
    new Promise((_resolve, reject) => {
      rejectStatus = reject
    })
  renderSignIn()
  await screen.findByRole('button', { name: 'Sign in' })
  expect(
    screen.queryByRole('link', {
      name: 'Have a referral code? Create an account',
    })
  ).not.toBeInTheDocument()
  expect(
    screen.queryByRole('link', { name: 'Sign up' })
  ).not.toBeInTheDocument()
  await act(async () => {
    rejectStatus(new Error('Status unavailable'))
  })
  await waitFor(() =>
    expect(
      screen.queryByRole('link', {
        name: 'Have a referral code? Create an account',
      })
    ).not.toBeInTheDocument()
  )
})
