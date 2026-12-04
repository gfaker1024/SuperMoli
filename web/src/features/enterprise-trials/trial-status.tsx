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
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { formatQuota, formatTimestamp } from '@/lib/format'

import type { TrialStatus } from './api'

export function TrialStatusDetails(props: { status: TrialStatus }) {
  const { t } = useTranslation()
  const status = props.status
  const labels = {
    none: t('Not an enterprise trial account'),
    pending: t('Awaiting trial grant'),
    active: t('Trial active'),
    expired: t('Trial expired'),
    exhausted: t('Trial quota exhausted'),
    blocked: t('Trial unavailable'),
    formal: t('Formal enterprise account'),
  }
  return (
    <div className='min-w-0 space-y-3 text-sm'>
      <Badge variant='outline'>{labels[status.state]}</Badge>
      {status.state !== 'none' && status.state !== 'formal' && (
        <>
          <p>
            {t('Trial deadline')}: {formatTimestamp(status.expires_at)}
          </p>
          <p>
            {t('Trial quota remaining')}: {formatQuota(status.amount_remaining)}{' '}
            / {formatQuota(status.amount_total)}
          </p>
          <p className='text-muted-foreground'>
            {t(
              'Trial quota is separate from wallet balance and is not transferred on conversion.'
            )}
          </p>
          {status.group && (
            <p className='break-all'>
              {t('Group')}: {status.group}
            </p>
          )}
          {status.models.length > 0 && (
            <div>
              <p>{t('Approved trial models')}</p>
              <ul className='list-inside list-disc break-all'>
                {status.models.map((model) => (
                  <li key={model}>{model}</li>
                ))}
              </ul>
            </div>
          )}
        </>
      )}
      {status.state === 'active' && (
        <p>
          {t(
            'Trial supports text Chat Completions and Responses. Other protocols require formal access.'
          )}
        </p>
      )}
      {status.state === 'formal' && (
        <p>
          {t(
            'Trial ended. Purchased quota follows the native wallet; unused trial quota is not transferred.'
          )}
        </p>
      )}
      {['pending', 'expired', 'exhausted', 'blocked'].includes(
        status.state
      ) && (
        <p>
          {t(
            'Contact the business representative who opened your account for assistance or formal procurement.'
          )}
        </p>
      )}
    </div>
  )
}
