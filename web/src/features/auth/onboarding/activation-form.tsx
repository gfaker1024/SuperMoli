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
import { useEffect, useRef, useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { PasswordInput } from '@/components/password-input'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { FieldGroup } from '@/components/ui/field'
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { LegalConsent } from '@/features/auth/components/legal-consent'
import type { SystemStatus } from '@/features/auth/types'
import { AuthOperationError } from '@/lib/secure-verification'

import { onboardingRequest } from './api'
import type { ActivationSecret } from './fragment'
import { activationSchema, type ActivationValues } from './schema'

const emptyValues: ActivationValues = {
  code: '',
  email: '',
  username: '',
  password: '',
  confirmPassword: '',
}

export function ActivationForm(props: {
  secret: ActivationSecret
  status: SystemStatus
  onClearSecret: () => void
}) {
  const { t } = useTranslation()
  const proof = props.secret?.kind === 'proof' ? props.secret.value : ''
  const form = useForm<ActivationValues>({
    resolver: zodResolver(
      activationSchema(
        Boolean(proof),
        props.status.referral_registration_enabled === true
      )
    ),
    defaultValues: {
      ...emptyValues,
      code:
        props.secret?.kind === 'invite' || props.secret?.kind === 'referral'
          ? props.secret.value
          : '',
    },
  })
  const [consent, setConsent] = useState(false)
  const enteredCode = useWatch({ control: form.control, name: 'code' })
  const referralEntry =
    !proof &&
    props.status.referral_registration_enabled === true &&
    props.secret?.kind !== 'invite' &&
    !enteredCode?.startsWith('smi_')
  const [outcome, setOutcome] = useState<'email' | 'account' | null>(null)
  const [failure, setFailure] = useState('')
  const mounted = useRef(true)
  const pending = useRef(false)
  const abort = useRef<AbortController | null>(null)
  const needsConsent = Boolean(
    props.status.user_agreement_enabled || props.status.privacy_policy_enabled
  )
  const mutation = useMutation({
    // No form values, passwords or proof tokens in mutation variables/results.
    mutationFn: async () => {
      const values = form.getValues()
      abort.current = new AbortController()
      const body = proof
        ? {
            proof,
            email: values.email,
            username: values.username,
            password: values.password,
          }
        : { code: values.code, email: values.email }
      await onboardingRequest<void>(
        `/api/onboarding/signup/${proof ? 'complete' : 'email'}`,
        { body, signal: abort.current.signal }
      )
    },
    retry: false,
    gcTime: 0,
    meta: { errorToast: false },
    onSuccess: () => {
      if (!mounted.current) return
      form.reset(emptyValues)
      setOutcome(proof ? 'account' : 'email')
      props.onClearSecret()
    },
    onError: (error) => {
      if (!mounted.current) return
      if (
        error instanceof AuthOperationError &&
        error.code === 'ONBOARDING_REFERRAL_INVALID'
      ) {
        form.setError(
          'code',
          { type: 'server', message: error.message },
          { shouldFocus: true }
        )
        return
      }
      if (
        error instanceof AuthOperationError &&
        error.code === 'ONBOARDING_PASSWORD_INVALID'
      ) {
        form.setError('password', { type: 'server', message: error.message })
        return
      }
      setFailure(error.message)
    },
    onSettled: () => {
      pending.current = false
    },
  })
  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
      abort.current?.abort()
      form.reset(emptyValues)
    }
  }, [form])
  const submit = form.handleSubmit(() => {
    if (pending.current || (needsConsent && !consent)) return
    pending.current = true
    setFailure('')
    mutation.mutate()
  })
  if (outcome) {
    return (
      <Alert>
        <AlertDescription role='status'>
          {outcome === 'account'
            ? t('Account created! Please sign in')
            : t(
                'Request accepted. If eligible, you will receive an email. Check your inbox or contact the administrator.'
              )}
          {outcome === 'email' && (
            <>
              <p>
                {t(
                  'Check your inbox and spam folder. Use the latest message within 10 minutes. Reopen your invitation or referral link to request another email.'
                )}
              </p>
              <Button variant='link' render={<a href='/activate' />}>
                {t('Start again')}
              </Button>
            </>
          )}
          {outcome === 'account' && (
            <Button variant='link' render={<a href='/sign-in' />}>
              {t('Sign in')}
            </Button>
          )}
        </AlertDescription>
      </Alert>
    )
  }

  const fields = proof
    ? [
        {
          name: 'email' as const,
          label: t('Email'),
          type: 'email',
          autoComplete: 'email',
        },
        {
          name: 'username' as const,
          label: t('Username'),
          type: 'text',
          autoComplete: 'username',
        },
        {
          name: 'password' as const,
          label: t('Password'),
          type: 'password',
          autoComplete: 'new-password',
        },
        {
          name: 'confirmPassword' as const,
          label: t('Confirm password'),
          type: 'password',
          autoComplete: 'new-password',
        },
      ]
    : [
        {
          name: 'code' as const,
          label: referralEntry
            ? t('Referral code')
            : t('Account invitation code'),
          type: 'password',
          autoComplete: 'off',
        },
        {
          name: 'email' as const,
          label: t('Email'),
          type: 'email',
          autoComplete: 'email',
        },
      ]
  let guidance = t(
    'Use the email bound to your invitation. New accounts start with zero quota.'
  )
  if (proof) {
    guidance = t(
      'Use the same email address that received this activation email. Verification links expire after 10 minutes.'
    )
  } else if (referralEntry) {
    guidance = t(
      'Use a referral code from an approved channel. Verify your email to register.'
    )
  }
  return (
    <Form {...form}>
      <form onSubmit={submit} className='space-y-4'>
        <p className='font-medium'>
          {proof
            ? t('Step 2: Set up your account')
            : t('Step 1: Verify your email')}
        </p>
        <p className='text-muted-foreground text-sm'>{guidance}</p>
        {proof && (
          <p className='text-muted-foreground text-sm'>
            {t('Password must contain between 8 and 128 characters.')}
          </p>
        )}
        <FieldGroup>
          {fields.map((item) => (
            <FormField
              key={item.name}
              control={form.control}
              name={item.name}
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{item.label}</FormLabel>
                  <FormControl>
                    {item.type === 'password' ? (
                      <PasswordInput
                        {...field}
                        autoComplete={item.autoComplete}
                        disabled={mutation.isPending}
                      />
                    ) : (
                      <Input
                        {...field}
                        type={item.type}
                        autoComplete={item.autoComplete}
                        disabled={mutation.isPending}
                      />
                    )}
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
          ))}
        </FieldGroup>
        <LegalConsent
          status={props.status}
          checked={consent}
          onCheckedChange={setConsent}
        />
        {failure && (
          <Alert variant='destructive'>
            <AlertDescription>
              {t(failure)}{' '}
              {t(
                'Check your email address and password requirements. If the link expired, reopen the original invitation or referral link and request a new verification email.'
              )}
            </AlertDescription>
          </Alert>
        )}
        <Button
          type='submit'
          className='w-full'
          disabled={mutation.isPending || (needsConsent && !consent)}
        >
          {proof ? t('Activate account') : t('Request verification email')}
        </Button>
        {proof && (
          <Button variant='link' render={<a href='/activate' />}>
            {t('Request verification email')}
          </Button>
        )}
      </form>
    </Form>
  )
}
