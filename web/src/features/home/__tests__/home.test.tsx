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
  isRedirect,
  RouterProvider,
} from '@tanstack/react-router'
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { AxiosAdapter } from 'axios'
import i18next from 'i18next'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { ThemeProvider } from '@/context/theme-provider'
import { ActivationPage } from '@/features/auth/onboarding'
import { useSystemConfig } from '@/hooks/use-system-config'
import zh from '@/i18n/locales/zh.json'
import { api } from '@/lib/api'
import { Route as SignInRoute } from '@/routes/(auth)/sign-in'
import { useAuthStore } from '@/stores/auth-store'
import { useSystemConfigStore } from '@/stores/system-config-store'

import { Home } from '..'

const originalAdapter = api.defaults.adapter
const clients: QueryClient[] = []
const requests: { method: string; url: string }[] = []
let customContent = ''
let siteBranding: Record<string, unknown> = {}

beforeEach(() => {
  customContent = ''
  siteBranding = {}
  requests.length = 0
  localStorage.clear()
  useAuthStore.getState().auth.reset('complete')
  useSystemConfigStore.setState(useSystemConfigStore.getInitialState())
  api.defaults.adapter = async (config) => {
    requests.push({ method: config.method ?? '', url: config.url ?? '' })
    let data: unknown
    if (config.url === '/api/home_page_content') {
      data = customContent
    } else if (config.url === '/api/notice') {
      data = ''
    } else if (config.url === '/api/status') {
      data = { ...siteBranding, setup: true }
    } else if (config.url === '/api/user/self') {
      data = { id: 2, username: 'customer', role: 1, quota: 0, used_quota: 0 }
    } else {
      throw new Error(`Unexpected request: ${config.url}`)
    }
    return {
      data: { success: true, data },
      status: 200,
      statusText: 'OK',
      headers: {},
      config,
    }
  }
})

afterEach(async () => {
  cleanup()
  api.defaults.adapter = originalAdapter
  for (const client of clients) client.clear()
  clients.length = 0
  useAuthStore.getState().auth.reset('complete')
  useSystemConfigStore.setState(useSystemConfigStore.getInitialState())
  await i18next.changeLanguage('en')
  i18next.removeResourceBundle('zh', 'translation')
  vi.restoreAllMocks()
  localStorage.clear()
})

function HomeFixture() {
  useSystemConfig({ autoLoad: true })
  return <Home />
}

function renderHome() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  clients.push(client)
  const root = createRootRoute()
  const router = createRouter({
    routeTree: root.addChildren([
      createRoute({
        getParentRoute: () => root,
        path: '/',
        component: HomeFixture,
      }),
      createRoute({
        getParentRoute: () => root,
        path: '/activate',
        component: ActivationPage,
      }),
    ]),
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  return render(
    <QueryClientProvider client={client}>
      <ThemeProvider>
        <RouterProvider router={router} />
      </ThemeProvider>
    </QueryClientProvider>
  )
}

it('missing site configuration shows the SuperMoli product brand and retains upstream attribution', async () => {
  renderHome()
  const banner = await screen.findByRole('banner')
  expect(await within(banner).findByText('SuperMoli')).toBeVisible()
  expect(
    within(banner).getByRole('img', { name: 'SuperMoli' })
  ).toHaveAttribute('src', '/supermoli-mark.svg')
  const footer = await screen.findByRole('contentinfo')
  expect(within(footer).getByRole('img')).toHaveAttribute(
    'src',
    '/supermoli-mark.svg'
  )
  expect(
    within(footer)
      .getAllByRole('link', { name: 'New API' })
      .some(
        (link) =>
          link.getAttribute('href') === 'https://github.com/QuantumNous/new-api'
      )
  ).toBe(true)
})

it('administrator site branding remains authoritative in the public header and footer', async () => {
  siteBranding = {
    system_name: 'Customer Workspace',
    logo: '/customer-mark.svg',
  }
  renderHome()
  const banner = await screen.findByRole('banner')
  expect(await within(banner).findByText('Customer Workspace')).toBeVisible()
  expect(
    within(banner).getByRole('img', { name: 'Customer Workspace' })
  ).toHaveAttribute('src', '/customer-mark.svg')
  const footer = await screen.findByRole('contentinfo')
  expect(within(footer).getByRole('img')).toHaveAttribute(
    'src',
    '/customer-mark.svg'
  )
})

it('anonymous visitors contact the business for access instead of unrestricted registration', async () => {
  renderHome()
  const main = await screen.findByRole('main', { name: 'SuperMoli platform' })
  expect(
    within(main).getAllByRole('button', { name: 'Contact for account access' })
      .length
  ).toBeGreaterThan(0)
  expect(main.querySelector('a[href="/sign-up"]')).toBeNull()
  expect(
    within(main).getByText(
      'Already invited? Open the activation link sent to your email.'
    )
  ).toBeVisible()
})

it('existing users keep the native dashboard destination', async () => {
  siteBranding = {
    onboarding_signup_enabled: true,
    referral_registration_enabled: true,
  }
  useAuthStore.getState().auth.setUser({ id: 2, username: 'customer', role: 1 })
  renderHome()
  const main = await screen.findByRole('main', { name: 'SuperMoli platform' })
  expect(
    within(main).getByRole('button', { name: 'Go to Dashboard' })
  ).toHaveAttribute('href', '/dashboard')
  expect(
    within(main).queryByRole('link', {
      name: 'Have a referral code? Create an account',
    })
  ).not.toBeInTheDocument()
})

it('visitors with only a referral code can enter the existing registration form while free registration is closed', async () => {
  siteBranding = {
    register_enabled: false,
    onboarding_signup_enabled: true,
    referral_registration_enabled: true,
  }
  const user = userEvent.setup()
  renderHome()
  const main = await screen.findByRole('main', { name: 'SuperMoli platform' })
  const entry = await within(main).findByRole('link', {
    name: 'Have a referral code? Create an account',
  })
  expect(entry).toHaveAttribute('href', '/activate')
  entry.focus()
  await user.keyboard('{Enter}')
  expect(await screen.findByLabelText('Referral code')).toHaveValue('')
  expect(screen.getByLabelText('Email')).toHaveValue('')
  expect(requests.every((request) => request.method === 'get')).toBe(true)
})

it.each([
  { onboarding_signup_enabled: true, referral_registration_enabled: false },
  { onboarding_signup_enabled: false, referral_registration_enabled: true },
  {
    onboarding_signup_enabled: true,
    referral_registration_enabled: true,
    self_use_mode_enabled: true,
  },
])(
  'does not advertise referral registration when unavailable: %j',
  async (status) => {
    siteBranding = status
    renderHome()
    const main = await screen.findByRole('main', { name: 'SuperMoli platform' })
    await waitFor(() =>
      expect(requests.some((request) => request.url === '/api/status')).toBe(
        true
      )
    )
    expect(
      within(main).queryByRole('link', {
        name: 'Have a referral code? Create an account',
      })
    ).not.toBeInTheDocument()
  }
)

it('contact opens by keyboard with configured email and WeChat actions and restores focus without submitting an application', async () => {
  siteBranding = {
    business_contact_email: 'sales@example.com',
    business_contact_wechat: 'example_wechat',
  }
  const user = userEvent.setup()
  renderHome()
  const main = await screen.findByRole('main', { name: 'SuperMoli platform' })
  const trigger = within(main).getAllByRole('button', {
    name: 'Contact for account access',
  })[0]
  trigger.focus()
  await user.keyboard('{Enter}')
  const dialog = await screen.findByRole('dialog', {
    name: 'Contact for account access',
  })
  expect(
    within(dialog).getByRole('link', { name: 'sales@example.com' })
  ).toHaveAttribute('href', 'mailto:sales@example.com')
  expect(within(dialog).getByText('example_wechat')).toBeVisible()
  expect(within(dialog).queryByText('400-000-0000')).not.toBeInTheDocument()
  const write = vi.spyOn(navigator.clipboard, 'writeText')
  await user.click(
    within(dialog).getByRole('button', { name: 'Copy email address' })
  )
  expect(write).toHaveBeenLastCalledWith('sales@example.com')
  await user.click(
    within(dialog).getByRole('button', { name: 'Copy WeChat ID' })
  )
  expect(write).toHaveBeenLastCalledWith('example_wechat')
  expect(
    dialog.querySelector('form, input, textarea, a[href^="tel:"]')
  ).toBeNull()
  expect(
    within(dialog).getByRole('button', { name: 'Sign in' })
  ).toHaveAttribute('href', '/sign-in')
  await user.keyboard('{Escape}')
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
  await waitFor(() => expect(trigger).toHaveFocus())
  expect(requests.filter((r) => r.method !== 'get')).toEqual([])
})

it('the preview copies a clearly marked placeholder request without calling an upstream', async () => {
  const user = userEvent.setup()
  renderHome()
  await screen.findByRole('main', { name: 'SuperMoli platform' })
  const write = vi.spyOn(navigator.clipboard, 'writeText')
  await user.click(screen.getByRole('button', { name: 'Copy request example' }))
  expect(write).toHaveBeenCalledWith(expect.stringContaining('YOUR_API_KEY'))
  expect(write).toHaveBeenCalledWith(
    expect.stringContaining('/v1/chat/completions')
  )
  expect(
    screen.getByText('Illustration only. No requests are sent.')
  ).toBeVisible()
  expect(requests.some((r) => r.url.startsWith('/v1/'))).toBe(false)
})

it('page navigation has real targets and preserves the original project attribution', async () => {
  renderHome()
  const banner = await screen.findByRole('banner')
  await screen.findByRole('main', { name: 'SuperMoli platform' })
  for (const id of ['capabilities', 'solutions', 'trust']) {
    expect(banner.querySelector(`a[href="#${id}"]`)).not.toBeNull()
    expect(document.querySelector(`#${id}`)).toBeVisible()
  }
  expect(
    screen
      .getAllByRole('link', { name: 'New API' })
      .some(
        (link) =>
          link.getAttribute('href') === 'https://github.com/QuantumNous/new-api'
      )
  ).toBe(true)
})

it('product tour advances via next button and step indicators without network requests', async () => {
  const user = userEvent.setup()
  renderHome()
  const preview = await screen.findByRole('figure', { name: 'Product preview' })
  expect(within(preview).getByText('1 / 5')).toBeVisible()
  expect(within(preview).getByText('Unified model catalog')).toBeVisible()
  expect(
    within(preview).getByRole('button', { name: 'Go to step 1' })
  ).toHaveAttribute('aria-current', 'step')

  await user.click(within(preview).getByRole('button', { name: 'Next' }))
  expect(within(preview).getByText('2 / 5')).toBeVisible()
  expect(within(preview).getByText('Test API calls quickly')).toBeVisible()
  expect(
    within(preview).getByRole('button', { name: 'Go to step 2' })
  ).toHaveAttribute('aria-current', 'step')

  await user.click(
    within(preview).getByRole('button', { name: 'Go to step 4' })
  )
  expect(within(preview).getByText('4 / 5')).toBeVisible()
  expect(within(preview).getByText('Scoped key management')).toBeVisible()
  expect(requests.some((r) => r.url.startsWith('/v1/'))).toBe(false)
})

it('product tour switches code example languages and copies matching placeholder snippets', async () => {
  const user = userEvent.setup()
  renderHome()
  const preview = await screen.findByRole('figure', { name: 'Product preview' })
  const write = vi.spyOn(navigator.clipboard, 'writeText')

  const pythonTab = within(preview).getByRole('tab', { name: 'Python' })
  await user.click(pythonTab)
  expect(pythonTab).toHaveAttribute('aria-selected', 'true')
  await user.click(
    within(preview).getByRole('button', { name: 'Copy request example' })
  )
  expect(write).toHaveBeenLastCalledWith(
    expect.stringContaining('from openai import OpenAI')
  )
  expect(write).toHaveBeenLastCalledWith(
    expect.stringContaining('YOUR_API_KEY')
  )

  const nodeTab = within(preview).getByRole('tab', { name: 'Node.js' })
  await user.click(nodeTab)
  expect(nodeTab).toHaveAttribute('aria-selected', 'true')
  await user.click(
    within(preview).getByRole('button', { name: 'Copy request example' })
  )
  expect(write).toHaveBeenLastCalledWith(
    expect.stringContaining('import OpenAI from "openai"')
  )
  expect(requests.some((r) => r.url.startsWith('/v1/'))).toBe(false)
})

it('contact dialog displays a clear fallback notice when business contacts are not configured', async () => {
  const user = userEvent.setup()
  renderHome()
  const main = await screen.findByRole('main', { name: 'SuperMoli platform' })
  await user.click(
    within(main).getAllByRole('button', {
      name: 'Contact for account access',
    })[0]
  )
  const dialog = await screen.findByRole('dialog', {
    name: 'Contact for account access',
  })
  expect(
    within(dialog).getByText(
      'Direct business contact channels are currently being updated. If you already received an invitation, open your activation link or sign in below.'
    )
  ).toBeVisible()
  expect(dialog.querySelector('form, input, textarea')).toBeNull()
})

it('authenticated users can open the bottom contact dialog without hanging and see the dashboard link', async () => {
  useAuthStore.getState().auth.setUser({ id: 1, username: 'admin', role: 100 })
  const user = userEvent.setup()
  renderHome()
  const main = await screen.findByRole('main', { name: 'SuperMoli platform' })
  const contactButtons = within(main).getAllByRole('button', {
    name: 'Contact for account access',
  })
  const bottomTrigger = contactButtons.at(-1)
  expect(bottomTrigger).toBeDefined()
  if (!bottomTrigger) throw new Error('Bottom contact button not found')
  await user.click(bottomTrigger)
  const dialog = await screen.findByRole('dialog', {
    name: 'Contact for account access',
  })
  expect(
    within(dialog).getByRole('button', { name: 'Go to Dashboard' })
  ).toHaveAttribute('href', '/dashboard')
  expect(
    within(dialog).queryByRole('button', { name: 'Sign in' })
  ).not.toBeInTheDocument()
  await user.keyboard('{Escape}')
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
})

it('preloading /sign-in while authenticated does not throw an href redirect, while direct navigation redirects', async () => {
  const futureEpoch = Math.floor(Date.now() / 1000) + 3600
  useAuthStore.getState().auth.setBundle({
    access_token: 'dummy',
    token_type: 'Bearer',
    access_expires_at: futureEpoch,
    user: { id: 1, username: 'admin', role: 100 },
    session: {
      sid: 'sid-test-1',
      current: true,
      login_method: 'password',
      ip: '127.0.0.1',
      user_agent: 'vitest',
      created_at: futureEpoch - 60,
      last_active_at: futureEpoch - 30,
      expires_at: futureEpoch,
    },
  })

  type SignInBeforeLoad = (context: {
    search?: { redirect?: string }
    preload: boolean
  }) => Promise<void>
  const beforeLoad = SignInRoute.options.beforeLoad as SignInBeforeLoad

  await expect(
    beforeLoad({ search: {}, preload: true })
  ).resolves.toBeUndefined()

  let caught: unknown
  try {
    await beforeLoad({ search: {}, preload: false })
  } catch (error) {
    caught = error
  }
  expect(isRedirect(caught)).toBe(true)
  if (isRedirect(caught)) {
    expect((caught.options as { href?: string }).href).toBe('/dashboard')
  }
})

it('service mode triggers open the configured business contact dialog without fake forms', async () => {
  siteBranding = {
    business_contact_email: 'sales@example.com',
  }
  const user = userEvent.setup()
  renderHome()
  const main = await screen.findByRole('main', { name: 'SuperMoli platform' })
  await user.click(
    within(main).getByRole('button', { name: 'Contact enterprise team' })
  )
  const dialog = await screen.findByRole('dialog', {
    name: 'Contact for account access',
  })
  expect(
    within(dialog).getByRole('link', { name: 'sales@example.com' })
  ).toBeVisible()
  expect(dialog.querySelector('form, input, textarea')).toBeNull()
})

it('language changes update the homepage and business dialog without reload', async () => {
  siteBranding = {
    business_contact_email: 'sales@example.com',
    business_contact_wechat: 'example_wechat',
  }
  const user = userEvent.setup()
  renderHome()
  await screen.findByRole('main', { name: 'SuperMoli platform' })
  i18next.addResourceBundle('zh', 'translation', zh.translation)
  await act(async () => {
    await i18next.changeLanguage('zh')
  })
  const label =
    zh.translation['Contact for account access' as keyof typeof zh.translation]
  await user.click(screen.getAllByRole('button', { name: label })[0])
  expect(screen.getByRole('dialog', { name: label })).toBeVisible()
  expect(
    screen.getByText(zh.translation['WeChat' as keyof typeof zh.translation])
  ).toBeVisible()
})

it('admin Markdown content remains authoritative over the default landing', async () => {
  customContent = '# Configured homepage'
  renderHome()
  await waitFor(() =>
    expect(
      screen.getByRole('heading', { name: 'Configured homepage' })
    ).toBeVisible()
  )
  expect(
    screen.queryByRole('main', { name: 'SuperMoli platform' })
  ).not.toBeInTheDocument()
})

it('admin HTML content keeps the native isolated document boundary', async () => {
  customContent =
    '<h1>Configured HTML</h1><script>window.untrusted = true</script>'
  const view = renderHome()
  const host = await waitFor(() => {
    const node = view.container.querySelector('.custom-home-content')
    if (!node) throw new Error('Custom content host is not ready')
    expect(node?.shadowRoot?.querySelector('h1')).toHaveTextContent(
      'Configured HTML'
    )
    return node
  })
  expect(host.shadowRoot?.querySelector('script')).toBeNull()
  expect(document.querySelector('h1')).toBeNull()
  expect(
    screen.queryByRole('main', { name: 'SuperMoli platform' })
  ).not.toBeInTheDocument()
})

it('admin URL content keeps its sandbox and receives native theme and language preferences', async () => {
  customContent = 'https://home.example.invalid'
  renderHome()
  const frame = (await screen.findByTitle(
    'Custom Home Page'
  )) as HTMLIFrameElement
  expect(frame).toHaveAttribute('src', customContent)
  expect(frame.getAttribute('sandbox')).toContain(
    'allow-top-navigation-by-user-activation'
  )
  expect(frame.getAttribute('sandbox')).not.toContain('allow-same-origin')
  const frameWindow = frame.contentWindow
  if (!frameWindow) throw new Error('Custom document window is not ready')
  const post = vi.spyOn(frameWindow, 'postMessage')
  fireEvent.load(frame)
  expect(post).toHaveBeenCalledWith({ themeMode: 'light' }, '*')
  expect(post).toHaveBeenCalledWith({ lang: 'en' }, '*')
})

it('loading custom content never flashes the default landing before the fresh response', async () => {
  const fallback = api.defaults.adapter as AxiosAdapter
  let complete: (() => void) | undefined
  api.defaults.adapter = (config) => {
    if (config.url !== '/api/home_page_content') return fallback(config)
    return new Promise((resolve) => {
      complete = () =>
        resolve({
          data: { success: true, data: '# Fresh configured homepage' },
          status: 200,
          statusText: 'OK',
          headers: {},
          config,
        })
    })
  }
  renderHome()
  await waitFor(() => expect(complete).toBeDefined())
  expect(screen.getByText('Loading...')).toBeVisible()
  expect(
    screen.queryByRole('main', { name: 'SuperMoli platform' })
  ).not.toBeInTheDocument()
  await act(async () => {
    if (!complete) throw new Error('Content response is not ready')
    complete()
  })
  expect(
    await screen.findByRole('heading', { name: 'Fresh configured homepage' })
  ).toBeVisible()
})

it('a failed content request retains the configured cached homepage', async () => {
  const fallback = api.defaults.adapter as AxiosAdapter
  localStorage.setItem('home_page_content', '# Saved configured homepage')
  api.defaults.adapter = async (config) => {
    if (config.url === '/api/home_page_content') {
      throw new Error('Owned content fixture unavailable')
    }
    return fallback(config)
  }
  renderHome()
  expect(
    await screen.findByRole('heading', { name: 'Saved configured homepage' })
  ).toBeVisible()
  expect(
    screen.queryByRole('main', { name: 'SuperMoli platform' })
  ).not.toBeInTheDocument()
})

it('an explicitly empty configuration clears stale cached custom content before showing the default landing', async () => {
  localStorage.setItem('home_page_content', '# Stale configured homepage')
  renderHome()
  await screen.findByRole('main', { name: 'SuperMoli platform' })
  expect(localStorage.getItem('home_page_content')).toBeNull()
  expect(
    screen.queryByRole('heading', { name: 'Stale configured homepage' })
  ).not.toBeInTheDocument()
})
