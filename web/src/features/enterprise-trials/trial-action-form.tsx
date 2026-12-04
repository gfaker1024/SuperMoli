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
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation } from '@tanstack/react-query'
import { useRef, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import {
  SecureVerificationDialog,
  useSecureVerification,
} from '@/features/auth/secure-verification'
import { AuthOperationError } from '@/lib/secure-verification'

import { changeTrial, getTrialOverview, type TrialOverview } from './api'

const grantSchema = z.object({
  reference: z
    .string()
    .regex(/^[a-z0-9][a-z0-9_-]{0,63}$/, 'Invalid parameters'),
})
const convertSchema = z.object({
  reference: z
    .string()
    .min(1, 'Invalid parameters')
    .max(255, 'Invalid parameters')
    .refine((value) => value === value.trim(), 'Invalid parameters'),
})

export function TrialActionForm(props: {
  userId: number
  overview: TrialOverview
  onComplete: () => void
  onBusy: (busy: boolean) => void
}) {
  const { t } = useTranslation()
  const verification = useSecureVerification()
  const action = props.overview.customer_ref ? 'convert' : 'grant'
  const ready =
    action === 'grant'
      ? props.overview.grant_ready
      : props.overview.convert_ready
  const form = useForm<{ reference: string }>({
    resolver: zodResolver(action === 'grant' ? grantSchema : convertSchema),
    defaultValues: { reference: '' },
  })
  const attempt = useRef<{
    operation: string
    reference: string
    inviteId: string
  } | null>(null)
  const pending = useRef(false)
  const [confirm, setConfirm] = useState(false)
  const [error, setError] = useState('')
  const [attempted, setAttempted] = useState(false)
  const [complete, setComplete] = useState(false)
  const mutation = useMutation({
    mutationFn: async () => {
      const previous = attempt.current
      const current = previous ?? {
        operation: crypto.randomUUID().replaceAll('-', ''),
        reference: form.getValues().reference,
        inviteId: props.overview.invite_id,
      }
      attempt.current = current
      if (previous) {
        // A lost response can mean the transaction committed. Reconcile first,
        // then retry the exact operation; never regenerate its key or payload.
        const fresh = await getTrialOverview(props.userId)
        const applied =
          action === 'grant'
            ? fresh.customer_ref === current.reference &&
              fresh.invite_id === current.inviteId
            : fresh.state === 'formal' &&
              fresh.conversion_ref === current.reference
        if (applied) return true
        if (
          (action === 'grant' && fresh.customer_ref) ||
          fresh.state === 'formal'
        ) {
          throw new AuthOperationError('Operation failed', '409')
        }
      }
      const body: Record<string, string | number> =
        action === 'grant'
          ? {
              user_id: props.userId,
              invite_id: current.inviteId,
              customer_ref: current.reference,
            }
          : { user_id: props.userId, trade_no: current.reference }
      let proof: string | undefined
      if (action === 'convert') {
        const result = await verification.requestVerification({
          scope: 'admin.enterprise_trial.convert',
          context: {
            user_id: props.userId,
            trade_no: current.reference,
            operation_id: current.operation,
            formal_group: props.overview.formal_group,
          },
          title: t('Convert to formal'),
          description: t(
            'End this trial now? Unused trial quota will not be transferred to the wallet. Purchased quota is accounted for separately.'
          ),
        })
        if (!result) {
          attempt.current = null
          setAttempted(false)
          return false
        }
        proof = result.proof_token
      }
      await changeTrial(action, body, current.operation, proof)
      return true
    },
    retry: false,
    gcTime: 0,
    meta: { errorToast: false },
    onSuccess: (completed) => {
      if (!completed) return
      setComplete(true)
      props.onComplete()
    },
    onError: (failure) => setError(failure.message),
    onSettled: () => {
      pending.current = false
      props.onBusy(false)
    },
  })
  const submit = form.handleSubmit(() => setConfirm(true))
  let submitLabel =
    action === 'grant' ? t('Grant enterprise trial') : t('Convert to formal')
  if (attempted) submitLabel = t('Check status and retry')
  if (complete) {
    return (
      <p role='status'>
        {t('Operation completed. Refresh status to see the latest result.')}
      </p>
    )
  }
  if (!ready && !attempted) {
    return (
      <Alert>
        <AlertDescription>
          {t(
            'Trial configuration or account eligibility is not ready. Contact the administrator.'
          )}
        </AlertDescription>
      </Alert>
    )
  }
  return (
    <>
      <Form {...form}>
        <form onSubmit={submit} className='space-y-3'>
          <FormField
            control={form.control}
            name='reference'
            render={({ field }) => (
              <FormItem>
                <FormLabel>
                  {action === 'grant'
                    ? t('Enterprise reference')
                    : t('Successful top-up order')}
                </FormLabel>
                <FormControl>
                  <Input
                    {...field}
                    disabled={attempted || mutation.isPending}
                    autoComplete='off'
                  />
                </FormControl>
                <FormMessage />
              </FormItem>
            )}
          />
          <p className='text-muted-foreground text-sm'>
            {action === 'grant'
              ? t(
                  'Use one canonical enterprise reference. The 14-day deadline starts at account activation, not at grant.'
                )
              : t(
                  'Only a confirmed enterprise purchase for this account can authorize conversion. This action does not credit funds.'
                )}
          </p>
          {error && (
            <Alert variant='destructive'>
              <AlertDescription>
                {t(error)}{' '}
                {t(
                  'Check status before retrying. The same operation and reference will be reused.'
                )}
              </AlertDescription>
            </Alert>
          )}
          <Button type='submit' disabled={mutation.isPending}>
            {submitLabel}
          </Button>
        </form>
      </Form>
      <SecureVerificationDialog {...verification.dialogProps} />
      <ConfirmDialog
        open={confirm}
        onOpenChange={(open) => {
          if (!mutation.isPending) setConfirm(open)
        }}
        title={
          action === 'grant'
            ? t('Grant enterprise trial')
            : t('Convert to formal')
        }
        desc={
          action === 'grant'
            ? t('Confirm the approved trial grant for this enterprise account?')
            : t(
                'End this trial now? Unused trial quota will not be transferred to the wallet. Purchased quota is accounted for separately.'
              )
        }
        confirmText={t('Confirm')}
        isLoading={mutation.isPending}
        handleConfirm={() => {
          if (pending.current) return
          pending.current = true
          props.onBusy(true)
          setAttempted(true)
          setError('')
          setConfirm(false)
          mutation.mutate()
        }}
      />
    </>
  )
}
