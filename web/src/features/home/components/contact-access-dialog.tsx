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
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { useStatus } from '@/hooks/use-status'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

export type ContactAccessDialogProps = {
  triggerLabel?: string
  triggerVariant?: 'default' | 'outline' | 'ghost' | 'link'
  triggerClassName?: string
  showArrow?: boolean
}

export function ContactAccessDialog(props: ContactAccessDialogProps) {
  const { t } = useTranslation()
  const { status } = useStatus()
  const isAuthenticated = Boolean(useAuthStore((state) => state.auth.user))
  const businessEmail = status?.business_contact_email?.trim() || ''
  const businessWeChat = status?.business_contact_wechat?.trim() || ''
  const hasContactDetails = Boolean(businessEmail || businessWeChat)
  const triggerLabel = props.triggerLabel ?? t('Contact for account access')
  const triggerVariant = props.triggerVariant ?? 'default'
  const showArrow = props.showArrow ?? true

  return (
    <Dialog
      title={t('Contact for account access')}
      description={t(
        'Tell the business team about your project before opening an account.'
      )}
      trigger={
        <Button
          size={triggerVariant === 'link' ? 'sm' : 'lg'}
          variant={triggerVariant}
          className={cn(
            triggerVariant === 'link'
              ? 'h-auto px-0 py-0 text-sm font-medium'
              : 'h-auto min-h-11 max-w-full py-3 whitespace-normal',
            props.triggerClassName
          )}
        >
          {triggerLabel}
          {showArrow && <span aria-hidden='true'>→</span>}
        </Button>
      }
      footer={
        isAuthenticated ? (
          <Button variant='outline' render={<Link to='/dashboard' />}>
            {t('Go to Dashboard')}
          </Button>
        ) : (
          <Button
            variant='outline'
            render={<Link to='/sign-in' preload={false} />}
          >
            {t('Sign in')}
          </Button>
        )
      }
    >
      <div className='space-y-5'>
        {hasContactDetails ? (
          <div className='bg-muted rounded-xl border p-5'>
            {businessEmail && (
              <div>
                <p className='text-muted-foreground text-sm'>{t('Email')}</p>
                <div className='mt-2 flex min-w-0 items-center gap-2'>
                  <a
                    href={`mailto:${businessEmail}`}
                    className='min-w-0 rounded-sm text-lg font-semibold wrap-anywhere underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-4'
                  >
                    {businessEmail}
                  </a>
                  <CopyButton
                    value={businessEmail}
                    tooltip={t('Copy email address')}
                  />
                </div>
              </div>
            )}
            {businessWeChat && (
              <div className={businessEmail ? 'mt-4' : undefined}>
                <p className='text-muted-foreground text-sm'>{t('WeChat')}</p>
                <div className='mt-2 flex min-w-0 items-center gap-2'>
                  <p className='min-w-0 text-lg font-semibold wrap-anywhere'>
                    {businessWeChat}
                  </p>
                  <CopyButton
                    value={businessWeChat}
                    tooltip={t('Copy WeChat ID')}
                  />
                </div>
              </div>
            )}
          </div>
        ) : (
          <div className='bg-muted/50 text-muted-foreground rounded-xl border border-dashed p-4 text-sm leading-relaxed'>
            {t(
              'Direct business contact channels are currently being updated. If you already received an invitation, open your activation link or sign in below.'
            )}
          </div>
        )}
        <p className='text-muted-foreground text-sm leading-relaxed'>
          {t('This page does not collect or submit application information.')}
        </p>
        <p className='text-sm leading-relaxed'>
          {t('Already invited? Open the activation link sent to your email.')}
        </p>
      </div>
    </Dialog>
  )
}
