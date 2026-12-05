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
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import { PromptInput, PromptInputTextarea } from '../prompt-input'

afterEach(() => vi.unstubAllGlobals())

test('attachment conversion failure reports an error, retains the draft and permits retry', async () => {
  vi.stubGlobal(
    'URL',
    class extends URL {
      static createObjectURL = vi.fn(() => 'blob:owned-test')
      static revokeObjectURL = vi.fn()
    }
  )
  const fetchFile = vi
    .fn()
    .mockRejectedValueOnce(new Error('synthetic read failure'))
    .mockResolvedValue({
      blob: async () => new Blob(['fixture'], { type: 'text/plain' }),
    })
  vi.stubGlobal('fetch', fetchFile)
  const onSubmit = vi.fn()
  const onError = vi.fn()
  render(
    <PromptInput onSubmit={onSubmit} onError={onError}>
      <textarea name='message' aria-label='Draft' />
      <button type='submit'>Send fixture</button>
    </PromptInput>
  )
  const user = userEvent.setup()
  await user.type(
    screen.getByRole('textbox', { name: 'Draft' }),
    'retained draft'
  )
  await user.upload(
    screen.getByLabelText('Upload files'),
    new File(['fixture'], 'fixture.txt', { type: 'text/plain' })
  )
  await user.click(screen.getByRole('button', { name: 'Send fixture' }))
  await waitFor(() =>
    expect(onError).toHaveBeenCalledWith(
      expect.objectContaining({ code: 'conversion' })
    )
  )
  expect(onSubmit).not.toHaveBeenCalled()
  expect(screen.getByRole('textbox', { name: 'Draft' })).toHaveValue(
    'retained draft'
  )
  await user.click(screen.getByRole('button', { name: 'Send fixture' }))
  await waitFor(() =>
    expect(onSubmit).toHaveBeenCalledWith(
      expect.objectContaining({
        text: 'retained draft',
        files: [
          expect.objectContaining({
            filename: 'fixture.txt',
            url: expect.stringMatching(/^data:text\/plain/),
          }),
        ],
      }),
      expect.anything()
    )
  )
})

test('conversion failure does not overwrite a new draft typed while reading files', async () => {
  vi.stubGlobal(
    'URL',
    class extends URL {
      static createObjectURL = vi.fn(() => 'blob:owned-test')
      static revokeObjectURL = vi.fn()
    }
  )
  let rejectRead: (error: Error) => void = () => undefined
  vi.stubGlobal(
    'fetch',
    vi.fn(
      () =>
        new Promise((_resolve, reject) => {
          rejectRead = reject
        })
    )
  )
  const onError = vi.fn()
  render(
    <PromptInput onSubmit={vi.fn()} onError={onError}>
      <PromptInputTextarea aria-label='Draft' />
      <button type='submit'>Send fixture</button>
    </PromptInput>
  )
  const user = userEvent.setup()
  const draft = screen.getByRole('textbox', { name: 'Draft' })
  await user.type(draft, 'old draft')
  await user.upload(
    screen.getByLabelText('Upload files'),
    new File(['fixture'], 'fixture.txt')
  )
  fireEvent.submit(draft.closest('form') as HTMLFormElement)
  await user.clear(draft)
  await user.type(draft, 'new draft')
  rejectRead(new Error('synthetic read failure'))
  await waitFor(() => expect(onError).toHaveBeenCalled())
  expect(draft).toHaveValue('new draft')
})
