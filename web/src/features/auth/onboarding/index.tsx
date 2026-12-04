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
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'

import { AuthLayout } from '../auth-layout'
import type { SystemStatus } from '../types'
import { ActivationForm } from './activation-form'
import { getOnboardingStatus } from './api'
import {
  captureActivationFragment,
  clearActivationSecret,
  readActivationSecret,
} from './fragment'

export function ActivationPage() {
  const { t } = useTranslation()
  const [secret, setSecret] = useState(readActivationSecret)
  const [formVersion, setFormVersion] = useState(0)
  const status = useQuery({
    queryKey: ['onboarding', 'capabilities'],
    queryFn: ({ signal }) => getOnboardingStatus(signal),
    retry: false,
    gcTime: 0,
    staleTime: 0,
    meta: { errorToast: false },
  })
  useEffect(() => {
    clearActivationSecret()
    function receiveFragment() {
      if (!window.location.hash) return
      setSecret(captureActivationFragment())
      setFormVersion((version) => version + 1)
    }
    window.addEventListener('hashchange', receiveFragment)
    receiveFragment()
    return () => {
      window.removeEventListener('hashchange', receiveFragment)
      clearActivationSecret()
    }
  }, [])
  let content = <LoadingState />
  if (status.isFetchedAfterMount) {
    if (status.isError) {
      content = (
        <ErrorState
          description={t(
            'Account entry is not available. Please contact the administrator.'
          )}
          onRetry={() => void status.refetch()}
        />
      )
    } else if (status.data?.onboarding_signup_enabled !== true) {
      content = (
        <Alert>
          <AlertDescription>
            {t(
              'Account entry is not available. Please contact the administrator.'
            )}
          </AlertDescription>
        </Alert>
      )
    } else {
      content = (
        <ActivationForm
          key={formVersion}
          secret={secret}
          status={status.data as SystemStatus}
          onClearSecret={() => setSecret(null)}
        />
      )
    }
  }
  return (
    <AuthLayout>
      <h2 className='text-2xl font-semibold'>{t('Activate account')}</h2>
      {content}
      <Button variant='link' render={<a href='/sign-in' />}>
        {t('Sign in')}
      </Button>
    </AuthLayout>
  )
}
