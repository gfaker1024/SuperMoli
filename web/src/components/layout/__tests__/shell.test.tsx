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
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import { Button } from '@/components/ui/button'
import { Sidebar, SidebarProvider } from '@/components/ui/sidebar'

import { Header } from '../components/header'
import { Main } from '../components/main'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  document.cookie = 'sidebar_state=; path=/; max-age=0'
})

test('header keeps its accessible landmark, controls and caller attributes', () => {
  const onClick = vi.fn()
  render(
    <SidebarProvider>
      <Header
        aria-label='Workspace header'
        data-testid='header'
        className='isolate'
      >
        <Button onClick={onClick}>Workspace action</Button>
      </Header>
    </SidebarProvider>
  )
  expect(screen.getByRole('banner', { name: 'Workspace header' })).toHaveClass(
    'isolate'
  )
  fireEvent.click(screen.getByRole('button', { name: 'Workspace action' }))
  expect(onClick).toHaveBeenCalledOnce()
})

test('header trigger and keyboard shortcut preserve native sidebar state', async () => {
  const user = userEvent.setup()
  const { container } = render(
    <SidebarProvider>
      <Header />
      <Sidebar>
        <a href='/keys'>Keys</a>
      </Sidebar>
    </SidebarProvider>
  )
  const sidebar = container.querySelector('[data-slot="sidebar"][data-state]')
  expect(sidebar).toHaveAttribute('data-state', 'expanded')
  await user.click(screen.getByRole('button', { name: 'Toggle Sidebar' }))
  expect(sidebar).toHaveAttribute('data-state', 'collapsed')
  expect(document.cookie).toContain('sidebar_state=false')
  fireEvent.keyDown(window, { key: 'b', ctrlKey: true })
  expect(sidebar).toHaveAttribute('data-state', 'expanded')
})

test('main lets long child content shrink without making the outer shell scroll', () => {
  render(
    <Main aria-label='Workspace content'>
      <pre>{'long-key-'.repeat(30)}</pre>
    </Main>
  )
  const main = screen.getByRole('main', { name: 'Workspace content' })
  expect(main).toHaveClass('min-h-0', 'min-w-0', 'overflow-hidden')
  expect(main.querySelector('pre')).toHaveTextContent('long-key-')
})

test('main preserves optional centered layout, custom classes and content', () => {
  render(
    <Main fluid={false} className='isolate'>
      <h1>Workspace</h1>
    </Main>
  )
  expect(screen.getByRole('main')).toHaveClass(
    'isolate',
    '@7xl/content:max-w-7xl'
  )
  expect(screen.getByRole('heading', { name: 'Workspace' })).toBeVisible()
})
