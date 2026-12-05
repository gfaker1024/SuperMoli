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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { formatQuota } from '@/lib/format'

import { getTrialOverview } from './api'
import { TrialActionForm } from './trial-action-form'
import { TrialStatusDetails } from './trial-status'

export function EnterpriseTrialDialog(props: {
  userId: number
  username: string
  onClose: () => void
  onSuccess?: () => void
}) {
  const { t } = useTranslation()
  const [busy, setBusy] = useState(false)

  const query = useQuery({
    queryKey: ['enterprise-trial', 'admin', props.userId],

    queryFn: ({ signal }) => getTrialOverview(props.userId, signal),

    retry: false,
    gcTime: 0,
    refetchOnWindowFocus: false,

    meta: { errorToast: false },
  })

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !busy) props.onClose()
      }}
      title={t('Enterprise trial')}
      description={props.username}
    >
      {query.isPending && <LoadingState />}

      {query.isError && (
        <ErrorState
          description={t(query.error.message)}
          onRetry={() => void query.refetch()}
        />
      )}

      {!query.isError && query.data && (
        <div className='space-y-4'>
          <TrialStatusDetails status={query.data} />

          {query.data.customer_ref && (
            <p className='text-sm break-all'>
              {t('Enterprise reference')}: {query.data.customer_ref}
            </p>
          )}

          {query.data.conversion_ref && (
            <p className='text-sm break-all'>
              {t('Successful top-up order')}: {query.data.conversion_ref}
            </p>
          )}

          {query.data.state === 'pending' && (
            <p className='text-sm break-all'>
              {t('Approved trial quota')}:{' '}
              {formatQuota(query.data.grant_amount)} ·{' '}
              {query.data.grant_models.join(', ')}
            </p>
          )}

          {query.data.state !== 'none' && query.data.state !== 'formal' && (
            <TrialActionForm
              key={query.data.customer_ref ? 'convert' : 'grant'}

              userId={props.userId}
              overview={query.data}
              onBusy={setBusy}

              onComplete={() => {
                void query.refetch()
                props.onSuccess?.()
              }}
            />
          )}

          <Button
            variant='outline'
            disabled={query.isFetching || busy}
            onClick={() => void query.refetch()}
          >
            {t('Refresh status')}
          </Button>
        </div>
      )}
    </Dialog>
  )
}
