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
import { afterEach, expect, it, vi } from 'vitest'

afterEach(() => {
  window.history.replaceState(null, '', '/')
  vi.resetModules()
})

it.each(['invite', 'proof', 'referral'] as const)(
  'clears the %s fragment and query before router bootstrap without persistent storage',
  async (kind) => {
    const value =
      kind === 'referral'
        ? 'a'.repeat(32)
        : (kind === 'invite' ? 'smi_' : '') + 'A'.repeat(43)
    window.history.replaceState(
      null,
      '',
      `/activate?redirect=external#${kind}=${value}`
    )
    const storage = vi.spyOn(Storage.prototype, 'setItem')
    const module = await import('../fragment')
    expect(window.location.hash).toBe('')
    expect(window.location.search).toBe('')
    expect(module.readActivationSecret()).toEqual({ kind, value })
    expect(storage).not.toHaveBeenCalled()
    module.clearActivationSecret()
    expect(module.readActivationSecret()).toBeNull()
  }
)

it.each([
  `/activate?proof=${'A'.repeat(43)}`,
  '/activate#proof=bad',
  `/activate#proof=${'A'.repeat(43)}&invite=bad`,
])(
  'rejects malformed or query-string credentials at %s while still cleaning the address',
  async (path) => {
    window.history.replaceState(null, '', path)
    const module = await import('../fragment')
    expect(module.readActivationSecret()).toBeNull()
    expect(window.location.hash + window.location.search).toBe('')
  }
)

it('preserves unrelated page fragments', async () => {
  window.history.replaceState(null, '', '/#solutions')
  const module = await import('../fragment')
  expect(module.readActivationSecret()).toBeNull()
  expect(window.location.hash).toBe('#solutions')
})
