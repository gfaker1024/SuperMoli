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
import { getCoreRowModel, useReactTable } from '@tanstack/react-table'
import { cleanup, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { Button } from '@/components/ui/button'

import { DataTableView } from '../data-table-view'

const columns = [
  { accessorKey: 'name', header: 'Customer', size: 800 },
  { accessorKey: 'quota', header: 'Quota', size: 640 },
]
const empty: { name: string; quota: number }[] = []
const rows = [{ name: 'Fixture customer', quota: 123.45 }]

function Fixture(props: {
  split?: boolean
  loading?: boolean
  populated?: boolean
  custom?: boolean
  onAction?: () => void
}) {
  const table = useReactTable({
    columns,
    data: props.populated ? rows : empty,
    getCoreRowModel: getCoreRowModel(),
  })
  return (
    <>
      <Button onClick={() => table.getColumn('quota')?.toggleVisibility()}>
        Toggle quota column
      </Button>
      <DataTableView
        table={table}
        splitHeader={props.split}
        applyHeaderSize
        isLoading={props.loading}
        emptyTitle='No customers found'
        emptyDescription='Adjust filters to find a customer.'
        emptyAction={<Button onClick={props.onAction}>Add customer</Button>}
        emptyContent={
          props.custom ? <span>Configured empty content</span> : undefined
        }
      />
    </>
  )
}

afterEach(cleanup)

it('empty tables retain column headers, accessible instructions and the caller action', async () => {
  const action = vi.fn()
  render(<Fixture onAction={action} />)
  const table = screen.getByRole('table')
  expect(within(table).getAllByRole('columnheader')).toHaveLength(2)
  expect(within(table).getByText('No customers found')).toBeVisible()
  expect(
    within(table).getByText('Adjust filters to find a customer.')
  ).toBeVisible()
  await userEvent.click(
    within(table).getByRole('button', { name: 'Add customer' })
  )
  expect(action).toHaveBeenCalledOnce()
})

it.each([false, true])(
  'empty colspan follows visible columns when splitHeader=%s',
  async (split) => {
    render(<Fixture split={split} />)
    const cell = screen.getByRole('cell')
    expect(cell).toHaveAttribute('colspan', '2')
    await userEvent.click(
      screen.getByRole('button', { name: 'Toggle quota column' })
    )
    expect(screen.getAllByRole('columnheader')).toHaveLength(1)
    expect(cell).toHaveAttribute('colspan', '1')
    await userEvent.click(
      screen.getByRole('button', { name: 'Toggle quota column' })
    )
    expect(screen.getAllByRole('columnheader')).toHaveLength(2)
    expect(cell).toHaveAttribute('colspan', '2')
  }
)

it.each([false, true])(
  'loading takes priority over empty instructions when splitHeader=%s',
  (split) => {
    render(<Fixture split={split} loading />)
    expect(screen.queryByText('No customers found')).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Add customer' })
    ).not.toBeInTheDocument()
    expect(screen.getAllByRole('cell').length).toBeGreaterThan(0)
  }
)

it('custom empty content remains authoritative inside its native spanning cell', () => {
  render(<Fixture custom />)
  expect(screen.getByRole('cell')).toHaveAttribute('colspan', '2')
  expect(screen.getByText('Configured empty content')).toBeVisible()
  expect(screen.queryByText('No customers found')).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: 'Add customer' })
  ).not.toBeInTheDocument()
})

it('populated rows retain their original values without an empty action', () => {
  render(<Fixture populated />)
  expect(screen.getByRole('cell', { name: 'Fixture customer' })).toBeVisible()
  expect(screen.getByRole('cell', { name: '123.45' })).toBeVisible()
  expect(screen.queryByText('No customers found')).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: 'Add customer' })
  ).not.toBeInTheDocument()
})
