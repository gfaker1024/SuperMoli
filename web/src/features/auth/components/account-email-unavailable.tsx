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

import { Alert, AlertDescription } from '@/components/ui/alert'
import { buttonVariants } from '@/components/ui/button'

export function AccountEmailUnavailable({
  kind,
}: {
  kind: 'password' | 'email'
}) {
  const { t } = useTranslation()
  const message =
    kind === 'password'
      ? t('Password recovery is currently unavailable. Please contact support.')
      : t('Email changes are currently unavailable. Please contact support.')
  return (
    <div className='space-y-3'>
      <Alert>
        <AlertDescription>{message}</AlertDescription>
      </Alert>
      <a className={buttonVariants({ variant: 'outline' })} href='/about'>
        {t('Contact support')}
      </a>
    </div>
  )
}
