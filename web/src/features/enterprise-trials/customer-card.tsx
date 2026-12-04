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

import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { useAuthStore } from '@/stores/auth-store'

import { getTrialSelf } from './api'
import { TrialStatusDetails } from './trial-status'

export function EnterpriseTrialCard() {
  const { t } = useTranslation()
  const userId = useAuthStore((s) => s.auth.user?.id)
  const query = useQuery({
    queryKey: ['enterprise-trial', 'self', userId],
    queryFn: ({ signal }) => getTrialSelf(signal),
    enabled: !!userId,
    retry: false,
    gcTime: 0,
    refetchOnWindowFocus: true,
    meta: { errorToast: false },
  })
  // Only an explicit feature-off response or an authenticated non-enterprise
  // result hides the card. Network/permission/database failures remain visible.
  if (
    !userId ||
    (query.error && 'code' in query.error && query.error.code === '404') ||
    (!query.isError && query.data?.state === 'none')
  ) {
    return null
  }
  return (
    <Card>
      <CardHeader className='flex-row items-center justify-between gap-3'>
        <CardTitle>{t('Enterprise trial')}</CardTitle>
        <Button
          size='sm'
          variant='outline'
          disabled={query.isFetching}
          onClick={() => void query.refetch()}
        >
          {t('Refresh status')}
        </Button>
      </CardHeader>
      <CardContent>
        {query.isPending && <LoadingState />}
        {query.isError && (
          <ErrorState
            description={t(query.error.message)}
            onRetry={() => void query.refetch()}
          />
        )}
        {!query.isError && query.data && (
          <TrialStatusDetails status={query.data} />
        )}
      </CardContent>
    </Card>
  )
}
