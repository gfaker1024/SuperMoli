/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.
*/

const SECRET_PATTERN =
  /\b(sk-[A-Za-z0-9_-]{8,}|sk_(live|test)_[A-Za-z0-9]{8,}|rk_(live|test)_[A-Za-z0-9]{8,}|pk_(live|test)_[A-Za-z0-9]{8,}|whsec_[A-Za-z0-9]{8,}|Bearer\s+[A-Za-z0-9._-]{8,})\b/gi
const EMAIL_PATTERN = /[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}/g

interface ParsedSentryDSN {
  endpoint: string
  publicKey: string
}

export function scrubObservabilityText(input: string): string {
  return input
    .replaceAll(SECRET_PATTERN, '[REDACTED_SECRET]')
    .replaceAll(EMAIL_PATTERN, '[REDACTED_EMAIL]')
}

export function parseSentryDSN(raw: string): ParsedSentryDSN | null {
  const trimmed = raw.trim()
  if (!trimmed) return null
  try {
    const parsed = new URL(trimmed)
    if (parsed.protocol !== 'https:' && parsed.protocol !== 'http:') return null
    const publicKey = parsed.username.trim()
    const projectId = parsed.pathname.replaceAll(/^\/+|\/+$/g, '')
    if (!publicKey || !projectId || projectId.includes('/')) return null
    return {
      endpoint: `${parsed.protocol}//${parsed.host}/api/${projectId}/store/`,
      publicKey,
    }
  } catch {
    return null
  }
}

let activeDSN: ParsedSentryDSN | null = null
let activeEnvironment = 'production'

export function reportClientError(
  message: string,
  extra?: Record<string, string>
): void {
  if (!activeDSN || typeof fetch !== 'function') return
  const safeExtra: Record<string, string> = {}
  if (extra) {
    for (const [k, v] of Object.entries(extra)) {
      if (/(secret|token|key|password|email|cookie)/i.test(k)) continue
      safeExtra[k] = scrubObservabilityText(v).slice(0, 1024)
    }
  }
  const eventId =
    typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
      ? crypto.randomUUID().replaceAll('-', '')
      : `${Date.now().toString(16)}${Math.random().toString(16).slice(2)}`.slice(
          0,
          32
        )
  const payload = {
    event_id: eventId,
    timestamp: new Date().toISOString(),
    platform: 'javascript',
    level: 'error',
    environment: activeEnvironment,
    message: scrubObservabilityText(message).slice(0, 1024),
    tags: {
      route:
        typeof window !== 'undefined' ? window.location.pathname : 'unknown',
    },
    extra: safeExtra,
  }
  void fetch(
    `${activeDSN.endpoint}?sentry_version=7&sentry_key=${encodeURIComponent(activeDSN.publicKey)}&sentry_client=supermoli-web/1.0`,
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
      keepalive: true,
    }
  ).catch(() => undefined)
}

/**
 * Install opt-in frontend Sentry error reporting when VITE_SENTRY_DSN is set.
 * Disabled by default for zero external network traffic in open-source builds.
 */
export function initClientSentry(): void {
  const env = (import.meta as { env?: Record<string, string | undefined> }).env
  const rawDSN = env?.VITE_SENTRY_DSN || ''
  activeDSN = parseSentryDSN(rawDSN)
  activeEnvironment = env?.VITE_SENTRY_ENVIRONMENT?.trim() || 'production'
  if (!activeDSN || typeof window === 'undefined') return

  window.addEventListener('error', (event) => {
    reportClientError(event.message || 'Unhandled window error', {
      filename: event.filename || '',
      stack: event.error instanceof Error ? event.error.stack || '' : '',
    })
  })
  window.addEventListener('unhandledrejection', (event) => {
    const reason =
      event.reason instanceof Error
        ? `${event.reason.name}: ${event.reason.message}`
        : String(event.reason)
    reportClientError(`Unhandled rejection: ${reason}`, {
      stack: event.reason instanceof Error ? event.reason.stack || '' : '',
    })
  })
}
