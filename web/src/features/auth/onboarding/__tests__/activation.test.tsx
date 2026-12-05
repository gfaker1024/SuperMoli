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
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError, type AxiosAdapter } from 'axios'
import { StrictMode } from 'react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { ActivationPage } from '..'
import { ActivationForm } from '../activation-form'
import { onboardingRequest } from '../api'

const originalAdapter = api.defaults.adapter
const code = `smi_${'A'.repeat(43)}`
const proof = 'B'.repeat(43)
const clients: QueryClient[] = []
beforeEach(() => useAuthStore.getState().auth.reset('complete'))
afterEach(() => {
  api.defaults.adapter = originalAdapter
  clients.forEach((client) => client.clear())
  clients.length = 0
  vi.restoreAllMocks()
  window.history.replaceState(null, '', '/')
})

function renderForm(hasProof = false, legal = false, strict = false) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  clients.push(client)
  const onClearSecret = vi.fn()
  const content = (
    <QueryClientProvider client={client}>
      <ActivationForm
        secret={
          hasProof
            ? { kind: 'proof', value: proof }
            : { kind: 'invite', value: code }
        }
        status={{ user_agreement_enabled: legal }}
        onClearSecret={onClearSecret}
      />
    </QueryClientProvider>
  )
  const view = render(strict ? <StrictMode>{content}</StrictMode> : content)
  return { client, onClearSecret, ...view }
}

it('StrictMode rehearsal preserves the invitation prefill for the actual mounted form', () => {
  renderForm(false, false, true)
  expect(screen.getByLabelText('Account invitation code')).toHaveValue(code)
})

it('a new mail proof on the current document clears the URL and replaces the stale request form', async () => {
  window.history.replaceState(null, '', '/activate')
  api.defaults.adapter = async (config) => ({
    data: { success: true, data: { onboarding_signup_enabled: true } },
    status: 200,
    statusText: 'OK',
    headers: {},
    config,
  })
  const client = new QueryClient()
  clients.push(client)
  const root = createRootRoute({ component: ActivationPage })
  const router = createRouter({
    routeTree: root.addChildren([
      createRoute({ getParentRoute: () => root, path: '/' }),
    ]),
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  await screen.findByLabelText('Email', { exact: true })
  await userEvent.type(
    screen.getByLabelText('Email', { exact: true }),
    'stale@example.invalid'
  )
  await act(async () => {
    window.history.replaceState(null, '', `/activate#proof=${proof}`)
    window.dispatchEvent(new HashChangeEvent('hashchange'))
  })
  expect(
    await screen.findByLabelText('Username', { exact: true })
  ).toBeVisible()
  expect(window.location.hash + window.location.search).toBe('')
  expect(screen.getByLabelText('Email', { exact: true })).toHaveValue('')
  expect(
    screen.queryByLabelText('Account invitation code')
  ).not.toBeInTheDocument()
  await act(async () => {
    window.history.replaceState(null, '', '/activate#proof=malformed')
    window.dispatchEvent(new HashChangeEvent('hashchange'))
  })
  expect(await screen.findByLabelText('Account invitation code')).toHaveValue(
    ''
  )
  expect(
    screen.queryByLabelText('Username', { exact: true })
  ).not.toBeInTheDocument()
  expect(window.location.hash).toBe('')
})

it('an anonymous mail request submits once, shows conditional acceptance and keeps secrets out of query state', async () => {
  let finish!: () => void
  const requests: string[] = []
  api.defaults.adapter = vi.fn<AxiosAdapter>((config) => {
    requests.push(config.url ?? '')
    expect(config.skipAuthRefresh).toBe(true)
    expect(config.singleUseAuthorization).toBe(false)
    expect(JSON.parse(config.data)).toEqual({
      email: 'customer@example.invalid',
      code,
    })
    return new Promise((resolve) => {
      finish = () =>
        resolve({
          data: { success: true },
          status: 202,
          statusText: 'Accepted',
          headers: {},
          config,
        })
    })
  })
  const { client, onClearSecret } = renderForm()
  await userEvent.type(
    screen.getByLabelText('Email', { exact: true }),
    'customer@example.invalid'
  )
  const submit = screen.getByRole('button', {
    name: 'Request verification email',
  })
  fireEvent.submit(submit.closest('form') as HTMLFormElement)
  fireEvent.submit(submit.closest('form') as HTMLFormElement)
  await waitFor(() =>
    expect(requests).toEqual(['/api/onboarding/signup/email'])
  )
  expect(submit).toBeDisabled()
  await act(async () => finish())
  expect(await screen.findByRole('status')).toHaveTextContent(
    'Request accepted. If eligible'
  )
  expect(onClearSecret).toHaveBeenCalledOnce()
  expect(
    JSON.stringify(
      client
        .getMutationCache()
        .getAll()
        .map((item) => item.state)
    )
  ).not.toContain(code)
  expect(
    screen.queryByLabelText('Account invitation code')
  ).not.toBeInTheDocument()
})

it('a proof requires consent and matching Unicode passwords, then creates no login session', async () => {
  const body: unknown[] = []
  api.defaults.adapter = vi.fn<AxiosAdapter>(async (config) => {
    body.push(JSON.parse(config.data))
    return {
      data: { success: true },
      status: 201,
      statusText: 'Created',
      headers: {},
      config,
    }
  })
  const { client } = renderForm(true, true)
  const submit = screen.getByRole('button', {
    name: 'Activate account',
  })
  expect(submit).toBeDisabled()
  await userEvent.click(screen.getByRole('checkbox'))
  await userEvent.type(
    screen.getByLabelText('Email', { exact: true }),
    'customer@example.invalid'
  )
  await userEvent.type(
    screen.getByLabelText('Username', { exact: true }),
    'customer'
  )
  fireEvent.change(screen.getByLabelText('Password', { exact: true }), {
    target: { value: '🦉'.repeat(128) },
  })
  fireEvent.change(screen.getByLabelText('Confirm password', { exact: true }), {
    target: { value: 'mismatch' },
  })
  await userEvent.click(submit)
  expect(await screen.findByText("Passwords don't match.")).toBeVisible()
  expect(body).toHaveLength(0)
  fireEvent.change(screen.getByLabelText('Confirm password', { exact: true }), {
    target: { value: '🦉'.repeat(128) },
  })
  await userEvent.click(submit)
  expect(await screen.findByRole('status')).toHaveTextContent(
    'Account created! Please sign in'
  )
  expect(body).toEqual([
    {
      proof,
      email: 'customer@example.invalid',
      username: 'customer',
      password: '🦉'.repeat(128),
    },
  ])
  expect(useAuthStore.getState().auth.user).toBeNull()
  expect(
    JSON.stringify(
      client
        .getMutationCache()
        .getAll()
        .map((item) => item.state)
    )
  ).not.toContain(proof)
})

it('an uncertain result discards Axios credentials and cause instead of caching the request', async () => {
  api.defaults.adapter = async (config) => {
    throw new AxiosError(`secret ${proof}`, 'ERR_NETWORK', config)
  }
  try {
    await onboardingRequest('/api/onboarding/signup/complete', {
      body: { proof, password: 'private chosen password' },
    })
    throw new Error('Expected failure')
  } catch (error) {
    expect(error).toMatchObject({
      message: 'Check the account or invitation before retrying.',
    })
    expect(error).not.toHaveProperty('cause')
    expect(error).not.toHaveProperty('config')
    expect(JSON.stringify(error)).not.toContain(proof)
  }
})

it('unmount aborts an in-flight mail request and never applies a late result', async () => {
  let signal: AbortSignal | undefined
  api.defaults.adapter = (config) => {
    signal = config.signal as AbortSignal
    return new Promise(() => {})
  }
  const view = renderForm()
  await userEvent.type(
    screen.getByLabelText('Email', { exact: true }),
    'customer@example.invalid'
  )
  await userEvent.click(
    screen.getByRole('button', {
      name: 'Request verification email',
    })
  )
  await waitFor(() => expect(signal).toBeDefined())
  view.unmount()
  expect(signal?.aborted).toBe(true)
  expect(view.onClearSecret).not.toHaveBeenCalled()
})

it('a previously cached open flag cannot expose a form before a fresh closed response', async () => {
  let finish!: () => void
  api.defaults.adapter = (config) =>
    new Promise((resolve) => {
      finish = () =>
        resolve({
          data: { success: true, data: { onboarding_signup_enabled: false } },
          status: 200,
          statusText: 'OK',
          headers: {},
          config,
        })
    })
  const client = new QueryClient()
  clients.push(client)
  client.setQueryData(['onboarding', 'capabilities'], {
    onboarding_signup_enabled: true,
  })
  const root = createRootRoute({ component: ActivationPage })
  const router = createRouter({
    routeTree: root.addChildren([
      createRoute({ getParentRoute: () => root, path: '/' }),
    ]),
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  await waitFor(() => expect(finish).toBeDefined())
  expect(screen.queryByLabelText('Email')).not.toBeInTheDocument()
  await act(async () => finish())
  expect(
    await screen.findByText(
      'Account entry is not available. Please contact the administrator.'
    )
  ).toBeVisible()
  expect(screen.queryByLabelText('Email')).not.toBeInTheDocument()
})

it('accepts a reusable referral without a prebound email and rejects an empty code', async () => {
  const { activationSchema } = await import('../schema')
  const values = {
    code: 'Ab3Def4Gh5Jk',
    email: 'new@example.invalid',
    username: '',
    password: '',
    confirmPassword: '',
  }
  expect(activationSchema(false, true).safeParse(values).success).toBe(true)
  expect(
    activationSchema(false, true).safeParse({ ...values, code: 'a'.repeat(32) })
      .success
  ).toBe(false)
  expect(
    activationSchema(false, true).safeParse({ ...values, code: '' }).success
  ).toBe(false)
  expect(activationSchema(false).safeParse(values).success).toBe(false)
})

it('an unavailable referral code is shown on its field without pretending an email was sent, and a corrected code can retry', async () => {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  clients.push(client)
  let attempts = 0
  api.defaults.adapter = async (config) => {
    attempts++
    if (attempts === 1) {
      throw new AxiosError(
        'Bad request',
        'ERR_BAD_REQUEST',
        config,
        undefined,
        {
          data: {
            code: 'ONBOARDING_REFERRAL_INVALID',
            message: 'ignored unsafe detail',
          },
          status: 400,
          statusText: 'Bad Request',
          headers: {},
          config,
        }
      )
    }
    return {
      data: { success: true },
      status: 202,
      statusText: 'Accepted',
      headers: {},
      config,
    }
  }
  const clear = vi.fn()
  render(
    <QueryClientProvider client={client}>
      <ActivationForm
        secret={null}
        status={{ referral_registration_enabled: true }}
        onClearSecret={clear}
      />
    </QueryClientProvider>
  )
  const user = userEvent.setup()
  const input = screen.getByLabelText('Referral code')
  await user.type(input, 'BadCode12345')
  await user.type(
    screen.getByLabelText('Email', { exact: true }),
    'customer@example.invalid'
  )
  await user.click(
    screen.getByRole('button', { name: 'Request verification email' })
  )
  expect(
    await screen.findByText(
      'Referral code is invalid or disabled. Check the code and try again.'
    )
  ).toBeVisible()
  expect(input).toHaveAttribute('aria-invalid', 'true')
  expect(input).toHaveFocus()
  expect(screen.queryByRole('status')).not.toBeInTheDocument()
  expect(clear).not.toHaveBeenCalled()
  expect(
    JSON.stringify(
      client
        .getMutationCache()
        .getAll()
        .map((mutation) => mutation.state)
    )
  ).not.toContain('BadCode12345')
  await user.clear(input)
  await user.type(input, 'GoodCode1234')
  await user.click(
    screen.getByRole('button', { name: 'Request verification email' })
  )
  expect(await screen.findByRole('status')).toHaveTextContent(
    'Request accepted. If eligible'
  )
  expect(attempts).toBe(2)
  expect(clear).toHaveBeenCalledOnce()
})

it('an enterprise invitation keeps its invitation label while referral registration is enabled', () => {
  const client = new QueryClient()
  clients.push(client)
  render(
    <QueryClientProvider client={client}>
      <ActivationForm
        secret={{ kind: 'invite', value: code }}
        status={{ referral_registration_enabled: true }}
        onClearSecret={() => {}}
      />
    </QueryClientProvider>
  )
  expect(screen.getByLabelText('Account invitation code')).toHaveValue(code)
  expect(screen.queryByLabelText('Referral code')).not.toBeInTheDocument()
})

it('activation uses the native password boundaries without extra content restrictions', async () => {
  const { activationSchema } = await import('../schema')
  const values = {
    code: '',
    email: 'customer@example.invalid',
    username: 'supermoli',
    password: '',
    confirmPassword: '',
  }
  for (const password of [
    '12345678',
    'supermoli',
    ' 密密密密密密 ',
    '🦉'.repeat(128),
  ]) {
    const result = activationSchema(true).safeParse({
      ...values,
      password,
      confirmPassword: password,
    })
    expect(result.success).toBe(true)
    if (result.success) expect(result.data.password).toBe(password)
  }
  for (const password of ['1234567', '🦉'.repeat(129)]) {
    const result = activationSchema(true).safeParse({
      ...values,
      password,
      confirmPassword: password,
    })
    expect(result.success).toBe(false)
    if (!result.success) {
      expect(result.error.issues).toContainEqual(
        expect.objectContaining({
          path: ['password'],
          message: 'Password must contain between 8 and 128 characters.',
        })
      )
    }
  }
})

it('native password errors appear at the password field and allow correcting the same activation', async () => {
  const adapter = vi.fn<AxiosAdapter>(async (config) => {
    if (adapter.mock.calls.length === 1) {
      throw new AxiosError(
        `unsafe ${proof}`,
        'ERR_BAD_REQUEST',
        config,
        undefined,
        {
          data: {
            success: false,
            code: 'ONBOARDING_PASSWORD_INVALID',
            message: `unsafe ${proof}`,
          },
          status: 400,
          statusText: 'Bad Request',
          headers: {},
          config,
        }
      )
    }
    expect(JSON.parse(config.data).password).toBe('12345678')
    return {
      data: { success: true },
      status: 201,
      statusText: 'Created',
      headers: {},
      config,
    }
  })
  api.defaults.adapter = adapter
  const { client } = renderForm(true)
  fireEvent.change(screen.getByLabelText('Email', { exact: true }), {
    target: { value: 'customer@example.invalid' },
  })
  fireEvent.change(screen.getByLabelText('Username', { exact: true }), {
    target: { value: 'customer' },
  })
  const password = screen.getByLabelText('Password', { exact: true })
  const confirmation = screen.getByLabelText('Confirm password', {
    exact: true,
  })
  fireEvent.change(password, {
    target: { value: 'A previously valid password 529!' },
  })
  fireEvent.change(confirmation, {
    target: { value: 'A previously valid password 529!' },
  })
  await userEvent.click(
    screen.getByRole('button', { name: 'Activate account' })
  )
  await waitFor(() => expect(password).toHaveAttribute('aria-invalid', 'true'))
  expect(password).toHaveAccessibleDescription(
    'Password must contain between 8 and 128 characters.'
  )
  expect(document.body.textContent).not.toContain('unsafe')
  const cached = client
    .getMutationCache()
    .getAll()
    .map((item) => item.state.error)
  expect(cached).not.toEqual([])
  expect(cached[0]?.cause).toBeUndefined()
  expect(JSON.stringify(cached)).not.toContain(proof)
  fireEvent.change(password, { target: { value: '12345678' } })
  fireEvent.change(confirmation, { target: { value: '12345678' } })
  await userEvent.click(
    screen.getByRole('button', { name: 'Activate account' })
  )
  expect(await screen.findByRole('status')).toHaveTextContent(
    'Account created! Please sign in'
  )
  expect(adapter).toHaveBeenCalledTimes(2)
})
