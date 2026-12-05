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
import { toast } from 'sonner'

import { reportClientError } from './sentry'
import {
  getServerErrorMessage,
  getServerErrorSources,
  isServerErrorCancelled,
} from './server-error-message'

const reportedErrors = new WeakSet<object>()

function extractRequestId(error: unknown): string | undefined {
  if (!error || typeof error !== 'object') return undefined
  const response = (
    error as {
      response?: {
        status?: number
        headers?: Record<string, unknown>
      }
    }
  ).response
  if (!response?.headers) return undefined
  const raw =
    response.headers['x-request-id'] ??
    response.headers['x-oneapi-request-id'] ??
    response.headers['X-Request-Id'] ??
    response.headers['X-Oneapi-Request-Id']
  return typeof raw === 'string' && raw.trim() ? raw.trim() : undefined
}

/** Also used when a failure has already been presented inline. */
export function markServerErrorHandled(error: unknown): void {
  for (const source of getServerErrorSources(error)) reportedErrors.add(source)
}

export function handleServerError(
  error: unknown,
  fallbackMessage?: string,
  presentation?: { title: string; description?: string }
): void {
  if (isServerErrorCancelled(error)) return
  const sources = getServerErrorSources(error)
  const reported = sources.some((source) => reportedErrors.has(source))
  markServerErrorHandled(error)
  if (reported) return
  const message =
    presentation?.title || getServerErrorMessage(error, fallbackMessage)
  const requestId = extractRequestId(error)
  const status = (error as { response?: { status?: number } })?.response?.status
  if (typeof status === 'number' && status >= 500) {
    reportClientError(`HTTP ${status}: ${message}`, {
      request_id: requestId || '',
      status: String(status),
    })
  }
  const descriptionParts: string[] = []
  if (presentation?.description) descriptionParts.push(presentation.description)
  if (requestId && typeof status === 'number' && status >= 500) {
    descriptionParts.push(`Request ID: ${requestId}`)
  }
  if (descriptionParts.length > 0) {
    toast.error(message, { description: descriptionParts.join(' · ') })
  } else {
    toast.error(message)
  }
}
