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
// Deliberately dependency-free: main imports this before router or status bootstrap.
export type ActivationSecret = {
  kind: 'invite' | 'proof' | 'referral'
  value: string
} | null

export function captureActivationFragment(): ActivationSecret {
  if (
    typeof window === 'undefined' ||
    !/^\/activate\/?$/.test(window.location.pathname)
  ) {
    return null
  }
  const fragment = window.location.hash
  window.history.replaceState(
    window.history.state,
    '',
    window.location.pathname
  )
  const match = /^#(invite|proof|referral)=([A-Za-z0-9_-]+)$/.exec(fragment)
  if (match) {
    const [, kind, value] = match
    if (
      (kind === 'invite' && /^smi_[A-Za-z0-9_-]{43}$/.test(value)) ||
      (kind === 'proof' && /^[A-Za-z0-9_-]{43}$/.test(value)) ||
      (kind === 'referral' && /^[A-Za-z0-9_-]{1,32}$/.test(value))
    ) {
      return { kind: kind as 'invite' | 'proof' | 'referral', value }
    }
  }
  return null
}

let secret = captureActivationFragment()

export function readActivationSecret(): ActivationSecret {
  return secret
}
export function clearActivationSecret(): void {
  secret = null
}
