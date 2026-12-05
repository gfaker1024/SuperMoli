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
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { Dialog } from '@/components/dialog'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { FieldGroup } from '@/components/ui/field'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import {
  invitationSchema,
  type InvitationValues,
} from '@/features/auth/onboarding/schema'
import { useStatus } from '@/hooks/use-status'
import { formatTimestamp } from '@/lib/format'

import { issueInvitation, type InvitationResult } from './api'

export function IssueInvitationDialog(props: { onClose: () => void }) {
  const { t } = useTranslation()
  const { status } = useStatus()
  const referralEnabled = status?.referral_registration_enabled === true
  const client = useQueryClient()
  const form = useForm<InvitationValues>({
    resolver: zodResolver(invitationSchema),
    defaultValues: {
      email: '',
      source_id: '',
      customer_kind: referralEnabled ? 'enterprise' : 'small_b',
      approval_ref: '',
    },
  })
  const operation = useRef('')
  const pending = useRef(false)
  const alive = useRef(true)
  const abort = useRef<AbortController | null>(null)
  const [result, setResult] = useState<InvitationResult | null>(null)
  const [error, setError] = useState('')
  const [attempted, setAttempted] = useState(false)
  const mutation = useMutation({
    mutationFn: async () => {
      abort.current = new AbortController()
      const response = await issueInvitation(
        form.getValues(),
        operation.current,
        abort.current.signal
      )
      // The one-time verifier never becomes mutation.data or query cache data.
      if (alive.current) {
        setResult(response)
        form.reset()
      }
    },
    retry: false,
    gcTime: 0,
    meta: { errorToast: false },
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: ['onboarding', 'invitations'] })
    },
    onError: (failure) => {
      if (alive.current) setError(failure.message)
    },
    onSettled: () => {
      pending.current = false
    },
  })
  useEffect(() => {
    if (referralEnabled && !attempted) {
      form.setValue('customer_kind', 'enterprise')
    }
  }, [referralEnabled, attempted, form])
  useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
      abort.current?.abort()
      operation.current = ''
      form.reset()
    }
  }, [form])
  const submit = form.handleSubmit(() => {
    if (pending.current) return
    pending.current = true
    operation.current ||= crypto.randomUUID().replaceAll('-', '')
    setAttempted(true)
    setError('')
    mutation.mutate()
  })
  const link = result?.code
    ? `${window.location.origin}/activate#invite=${result.code}`
    : ''
  const delivery =
    result && link
      ? t(
          'Account invitation for {{email}}\nActivate before: {{expires}}\nOpen this link: {{link}}\nRequest a verification email using the bound email address, then open the latest email within 10 minutes to create your account.\nThis invitation can be used once. Keep it private.',
          {
            email: result.invite.email,
            expires: formatTimestamp(result.invite.expires_at),
            link,
            interpolation: { escapeValue: false },
          }
        )
      : ''
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !mutation.isPending) props.onClose()
      }}
      title={t('Issue account invitation')}
      description={t(
        'Only issue invitations for approved applications. Invites are bound to email and expire in seven days.'
      )}
    >
      {result ? (
        <div className='space-y-4'>
          <p className='text-muted-foreground text-sm break-all'>
            {result.invite.id} · {result.invite.email}
          </p>
          <p>
            {t('Expiration time')}: {formatTimestamp(result.invite.expires_at)}
          </p>
          {result.code && (
            <p>
              {t(
                'Invitation created. No email has been sent. Copy the instructions and send them to the recipient.'
              )}
            </p>
          )}
          <Alert>
            <AlertDescription>
              {t(
                'Closing this dialog removes the code. If the response was lost, revoke this invitation and issue a new one.'
              )}
            </AlertDescription>
          </Alert>
          {result.code ? (
            <>
              <p className='font-mono text-sm break-all'>{result.code}</p>
              <CopyButton
                value={result.code}
                size='sm'
                variant='outline'
                tooltip={t('Copy invitation code')}
              >
                {t('Copy invitation code')}
              </CopyButton>
              {result.activation_available ? (
                <>
                  <CopyButton
                    value={delivery}
                    size='sm'
                    variant='outline'
                    tooltip={t('Copy invitation instructions')}
                  >
                    {t('Copy invitation instructions')}
                  </CopyButton>
                  <CopyButton
                    value={link}
                    size='sm'
                    variant='outline'
                    tooltip={t('Copy activation link')}
                  >
                    {t('Copy activation link')}
                  </CopyButton>
                </>
              ) : (
                <Alert>
                  <AlertDescription>
                    {t(
                      'Account entry is not available. Please contact the administrator.'
                    )}
                  </AlertDescription>
                </Alert>
              )}
            </>
          ) : (
            <p role='status'>
              {t(
                'This invitation already exists. Its code cannot be retrieved.'
              )}
            </p>
          )}
          <Button onClick={props.onClose}>{t('Close')}</Button>
        </div>
      ) : (
        <Form {...form}>
          <form onSubmit={submit} className='space-y-4'>
            {referralEnabled && (
              <p>
                {t(
                  'This form is for enterprise invitations. Small businesses register through an approved channel referral link.'
                )}
              </p>
            )}
            <FieldGroup>
              {(
                [
                  {
                    name: 'email',
                    label: t('Email'),
                    description: t(
                      "Use the recipient's email. They must verify this address to activate the account."
                    ),
                  },
                  {
                    name: 'source_id',
                    label: t('Source ID'),
                    description: t(
                      'A source label for your records, for example sales_wechat. Use lowercase letters, digits, _ or -.'
                    ),
                  },
                  {
                    name: 'approval_ref',
                    label: t('Approval reference'),
                    description: t(
                      'Reference your offline approval record, for example SM-20261104-001. No online approval is required.'
                    ),
                  },
                ] as const
              ).map((item) => (
                <FormField
                  key={item.name}
                  control={form.control}
                  name={item.name}
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{item.label}</FormLabel>
                      <FormControl>
                        <Input
                          {...field}
                          type={item.name === 'email' ? 'email' : 'text'}
                          disabled={attempted}
                        />
                      </FormControl>
                      <FormDescription>{item.description}</FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              ))}
              <FormField
                control={form.control}
                name='customer_kind'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Customer type')}</FormLabel>
                    <FormControl>
                      <NativeSelect {...field} disabled={attempted}>
                        {!referralEnabled && (
                          <NativeSelectOption value='small_b'>
                            {t('Small business')}
                          </NativeSelectOption>
                        )}
                        <NativeSelectOption value='enterprise'>
                          {t('Enterprise')}
                        </NativeSelectOption>
                      </NativeSelect>
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </FieldGroup>
            {error && (
              <Alert variant='destructive'>
                <AlertDescription>{t(error)}</AlertDescription>
              </Alert>
            )}
            <Button type='submit' disabled={mutation.isPending}>
              {attempted ? t('Retry') : t('Issue account invitation')}
            </Button>
          </form>
        </Form>
      )}
    </Dialog>
  )
}
