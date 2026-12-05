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
import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { Dialog } from '@/components/dialog'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { onboardingRequest } from '@/features/auth/onboarding/api'
import {
  SecureVerificationDialog,
  useSecureVerification,
} from '@/features/auth/secure-verification'
import { toIntlLocale } from '@/i18n/languages'
import { formatTimestamp, formatNumber } from '@/lib/format'
import { useAuthStore } from '@/stores/auth-store'

import { useReferralOverview } from './use-referral-overview'

export function ReferralPanel(props: {
  userId?: number
  username?: string
  onClose?: () => void
}) {
  const { t, i18n } = useTranslation()
  const actor = useAuthStore((s) => s.auth.user?.id)
  const [page, setPage] = useState(1)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const verification = useSecureVerification()
  const queryClient = useQueryClient()
  const lifetime = useRef(new AbortController())
  useEffect(() => {
    const controller = new AbortController()
    lifetime.current = controller
    return () => controller.abort()
  }, [])
  const query = useReferralOverview(props.userId, page)
  const [draftRate, setDraftRate] = useState<string | null>(null)
  const rate = draftRate ?? String((query.data?.rebate_bps ?? 200) / 100)
  async function changePermission(rateOnly = false) {
    if (!props.userId || !query.data || busy) return
    let action: 'set_referral_rate' | 'revoke_referral' | 'grant_referral' =
      'grant_referral'
    if (query.data.enabled) action = 'revoke_referral'
    if (rateOnly) action = 'set_referral_rate'
    if (
      action !== 'revoke_referral' &&
      (!/^\d{1,3}(?:\.\d{1,2})?$/.test(rate) || Number(rate) > 100)
    ) {
      setError(
        'Enter a percentage from 0 to 100 with up to two decimal places.'
      )
      return
    }
    setBusy(true)
    setError('')
    try {
      const context = {
        user_id: props.userId,
        action,
        ...(action !== 'revoke_referral'
          ? { rebate_bps: Math.round(Number(rate) * 100) }
          : {}),
      }
      let actionLabel = 'Revoke referral access'
      if (action === 'grant_referral') actionLabel = 'Grant referral access'
      if (action === 'set_referral_rate') actionLabel = 'Update reward rate'
      let description = `${props.username} · ${t(actionLabel)}`
      if (action !== 'revoke_referral') {
        description += ` · ${formatNumber(Number(rate), toIntlLocale(i18n.resolvedLanguage || i18n.language))}%`
      }
      const proof = await verification.requestVerification({
        scope: 'admin.user.manage',
        context,
        title: t('Referral access'),
        description,
      })
      if (!proof) return
      if (
        lifetime.current.signal.aborted ||
        useAuthStore.getState().auth.user?.id !== actor
      ) {
        return
      }
      await onboardingRequest('/api/referrals/permission', {
        admin: true,
        body: context,
        proof: proof.proof_token,
        signal: lifetime.current.signal,
      })
      await queryClient.invalidateQueries({ queryKey: ['referrals', actor] })
    } catch {
      setError('Operation failed')
      await query.refetch()
    } finally {
      setBusy(false)
    }
  }
  const link = query.data?.code
    ? `${window.location.origin}/activate#referral=${encodeURIComponent(query.data.code)}`
    : ''
  const content = (
    <div className='space-y-4'>
      {query.isPending && <LoadingState />}
      {query.isError && (
        <ErrorState
          description={t(query.error.message)}
          onRetry={() => void query.refetch()}
        />
      )}
      {!query.isError && query.data && (
        <>
          <p>
            {t(
              query.data.enabled
                ? 'Referral access enabled'
                : 'Referral access disabled'
            )}
          </p>
          <p className='text-muted-foreground text-sm'>
            {t(
              query.data.rewards_enabled
                ? 'Rewards use credited API quota, not the cash payment amount.'
                : 'Referral rewards are not enabled.'
            )}
          </p>
          {!query.data.registration_enabled && (
            <p>
              {t(
                'Account entry is not available. Please contact the administrator.'
              )}
            </p>
          )}
          {link && (
            <>
              <div className='flex gap-2'>
                <Input
                  value={query.data.code}
                  readOnly
                  aria-label={t('Referral code')}
                />
                <CopyButton value={query.data.code} tooltip={t('Copy')} />
              </div>
              <div className='flex gap-2'>
                <Input value={link} readOnly aria-label={t('Referral link')} />
                <CopyButton value={link} tooltip={t('Copy referral link')} />
              </div>
            </>
          )}
          {props.userId && (
            <div className='space-y-2'>
              <Label htmlFor='referral-reward-rate'>
                {t('Reward rate (%)')}
              </Label>
              <Input
                id='referral-reward-rate'
                type='text'
                inputMode='decimal'
                value={rate}
                onChange={(event) => setDraftRate(event.target.value)}
                disabled={busy || query.isFetching}
              />
              <p className='text-muted-foreground text-sm'>
                {t('Rate changes apply to future successful top-ups only.')}
              </p>
              {query.data.enabled && (
                <Button
                  variant='outline'
                  disabled={busy || query.isFetching}
                  onClick={() => void changePermission(true)}
                >
                  {t('Update reward rate')}
                </Button>
              )}
            </div>
          )}
          {props.userId && (
            <Button
              disabled={busy || query.isFetching}
              onClick={() => void changePermission()}
            >
              {t(
                query.data.enabled
                  ? 'Revoke referral access'
                  : 'Grant referral access'
              )}
            </Button>
          )}
          {error && <p role='alert'>{t(error)}</p>}
          <p>
            {t('Referral registrations')}:{' '}
            {formatNumber(
              query.data.total,
              toIntlLocale(i18n.resolvedLanguage || i18n.language)
            )}
          </p>
          <ul className='space-y-2 text-sm'>
            {query.data.items.map((item) => (
              <li key={item.id}>
                {props.userId
                  ? `${t('User ID')} #${item.user_id}`
                  : item.masked_email || '—'}{' '}
                · {formatTimestamp(item.created_at)}
              </li>
            ))}
          </ul>
          <div className='flex gap-2'>
            <Button
              variant='outline'
              disabled={page <= 1 || query.isFetching}
              onClick={() => setPage(page - 1)}
            >
              {t('Previous')}
            </Button>
            <Button
              variant='outline'
              disabled={page * 10 >= query.data.total || query.isFetching}
              onClick={() => setPage(page + 1)}
            >
              {t('Next')}
            </Button>
            <Button
              variant='outline'
              disabled={busy || query.isFetching}
              onClick={() => void query.refetch()}
            >
              {t('Refresh status')}
            </Button>
          </div>
        </>
      )}
    </div>
  )
  return (
    <>
      {props.userId ? (
        <Dialog
          open={!verification.isActive}
          onOpenChange={(open) => {
            if (!open && !busy) props.onClose?.()
          }}
          title={t('Referral access')}
          description={props.username}
        >
          {content}
        </Dialog>
      ) : (
        <Card>
          <CardHeader>
            <CardTitle>{t('Referral Program')}</CardTitle>
          </CardHeader>
          <CardContent>{content}</CardContent>
        </Card>
      )}
      <SecureVerificationDialog {...verification.dialogProps} />
    </>
  )
}
