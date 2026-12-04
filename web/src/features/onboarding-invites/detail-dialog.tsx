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
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { onboardingRequest } from '@/features/auth/onboarding/api'
import { formatTimestamp } from '@/lib/format'

import type { InvitationDetail } from './api'

export function InvitationDetailDialog(props: {
  id: string
  onClose: () => void
}) {
  const { t } = useTranslation()
  const detail = useQuery({
    queryKey: ['onboarding', 'invitations', 'detail', props.id],
    queryFn: ({ signal }) =>
      onboardingRequest<InvitationDetail>(
        `/api/onboarding/invites/${props.id}`,
        { method: 'GET', admin: true, authenticatedRead: true, signal }
      ),
    retry: false,
    gcTime: 0,
    meta: { errorToast: false },
  })
  const item = detail.data?.invite
  const actions: Record<string, string> = {
    issued: t('Issued'),
    used: t('Used'),
    revoked: t('Revoked'),
  }
  const reasons: Record<string, string> = {
    security: t('Security'),
    other: t('Other'),
    issued_in_error: t('Issued in error'),
    recipient_changed: t('Recipient changed'),
    delivery_lost: t('Delivery lost'),
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) props.onClose()
      }}
      title={t('Invitation details')}
    >
      {detail.isPending && <LoadingState />}
      {detail.isError && (
        <ErrorState
          description={t(detail.error.message)}
          onRetry={() => void detail.refetch()}
        />
      )}
      {item && (
        <div className='space-y-3 text-sm break-words'>
          <p>
            {t('ID')}: <span className='font-mono break-all'>{item.id}</span>
          </p>
          <p>
            {t('Email')}: {item.email}
          </p>
          <p>
            {t('Source ID')}: {item.source_id}
          </p>
          <p>
            {t('Approval reference')}: {item.approval_ref}
          </p>
          <p>
            {t('Expiration time')}: {formatTimestamp(item.expires_at)}
          </p>
          <p>
            {t('User ID')}: {item.used_by || '—'}
          </p>
          <ul className='space-y-2' aria-label={t('Invitation events')}>
            {detail.data?.events.map((event) => (
              <li
                key={event.id}
                className='border-border rounded-md border p-2'
              >
                {formatTimestamp(event.created_at)} ·{' '}
                {actions[event.action] ?? t('Unknown')} · {event.actor_user_id}{' '}
                {reasons[event.reason_code] ?? ''}
              </li>
            ))}
          </ul>
        </div>
      )}
    </Dialog>
  )
}
