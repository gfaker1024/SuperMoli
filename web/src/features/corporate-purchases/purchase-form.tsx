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
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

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
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'

import type { Admission, Purchase, PurchaseBody, PurchaseConfig } from './api'
import { parseCNY, positiveUnits } from './intent'

export function PurchaseForm(props: {
  kind: 'create' | 'confirm' | 'activate'
  userId: number
  config: PurchaseConfig
  order?: Purchase
  admission?: Admission
  disabled: boolean
  onSubmit: (body: PurchaseBody) => void
}) {
  const { t } = useTranslation()
  const reference = props.admission?.admission.customer_ref ?? ''
  const schema = z
    .object({
      business_no: z.string(),
      amount: z.string(),
      native_units: z.string(),
      quote_version: z.string(),
      receiving_account: z.string(),
      receipt_reference: z.string(),
      customer_ref: z.string(),
    })
    .superRefine((values, ctx) => {
      if (props.kind !== 'activate') {
        try {
          const cents = parseCNY(values.amount)
          if (props.kind === 'confirm' && cents !== props.order?.cny_fen) {
            throw new Error()
          }
        } catch {
          ctx.addIssue({
            code: 'custom',
            path: ['amount'],
            message: t(
              'Enter the full CNY amount with at most two decimal places.'
            ),
          })
        }
      }
      if (props.kind === 'create') {
        for (const field of ['business_no', 'quote_version'] as const) {
          if (
            !/^[A-Z0-9][A-Z0-9_-]{0,63}$/.test(
              values[field].trim().toUpperCase()
            )
          ) {
            ctx.addIssue({
              code: 'custom',
              path: [field],
              message: t('Use 1–64 letters, digits, underscores or hyphens.'),
            })
          }
        }
        try {
          positiveUnits(values.native_units)
        } catch {
          ctx.addIssue({
            code: 'custom',
            path: ['native_units'],
            message: t('Enter a positive whole number.'),
          })
        }
        if (
          !props.config.receiving_accounts.includes(values.receiving_account)
        ) {
          ctx.addIssue({
            code: 'custom',
            path: ['receiving_account'],
            message: t('Select a receiving account alias.'),
          })
        }
      }
      if (
        props.kind === 'confirm' &&
        !/^[A-Z0-9][A-Z0-9_/-]{0,127}$/.test(
          values.receipt_reference.trim().toUpperCase()
        )
      ) {
        ctx.addIssue({
          code: 'custom',
          path: ['receipt_reference'],
          message: t(
            'Use 1–128 letters, digits, underscores, hyphens or slashes.'
          ),
        })
      }
      if (
        props.kind === 'activate' &&
        (!/^[a-z0-9][a-z0-9_-]{0,63}$/.test(values.customer_ref.trim()) ||
          (reference && values.customer_ref.trim() !== reference))
      ) {
        ctx.addIssue({
          code: 'custom',
          path: ['customer_ref'],
          message: t('Use the approved lowercase enterprise reference.'),
        })
      }
    })
  const form = useForm<z.infer<typeof schema>>({
    resolver: zodResolver(schema),
    defaultValues: {
      business_no: '',
      amount: '',
      native_units: '',
      quote_version: '',
      receiving_account:
        props.config.receiving_accounts.length === 1
          ? props.config.receiving_accounts[0]
          : '',
      receipt_reference: '',
      customer_ref: reference,
    },
  })
  const fields = {
    create: ['business_no', 'amount', 'native_units', 'quote_version'],
    confirm: ['amount', 'receipt_reference'],
    activate: ['customer_ref'],
  } as const
  const titles = {
    create: t('Create purchase quote'),
    confirm: t('Confirm bank receipt'),
    activate: t('Activate formal access'),
  }
  const labels = {
    business_no: t('Business order number'),
    amount: t('Actual CNY amount (yuan)'),
    native_units: t('Native USD-equivalent units'),
    quote_version: t('Quote version'),
    receipt_reference: t('Bank receipt reference'),
    customer_ref: t('Enterprise reference'),
  }
  return (
    <Form {...form}>
      <form
        className='flex flex-col gap-4'
        onSubmit={form.handleSubmit((values) => {
          let body: PurchaseBody
          if (props.kind === 'create') {
            body = {
              user_id: props.userId,
              business_no: values.business_no.trim().toUpperCase(),
              cny_fen: parseCNY(values.amount),
              native_units: positiveUnits(values.native_units),
              quote_version: values.quote_version.trim().toUpperCase(),
              receiving_account: values.receiving_account,
            }
          } else if (props.kind === 'confirm' && props.order) {
            body = {
              paid_cny_fen: parseCNY(values.amount),
              receipt_reference: values.receipt_reference.trim().toUpperCase(),
              receiving_account: props.order.receiving_account,
            }
          } else {
            body = {
              user_id: props.userId,
              customer_ref: values.customer_ref.trim(),
              formal_group: props.config.formal_group,
            }
          }
          props.onSubmit(body)
        })}
      >
        <div className='grid gap-4 sm:grid-cols-2'>
          {fields[props.kind].map((name) => (
            <FormField
              key={name}
              control={form.control}
              name={name}
              render={({ field }) => (
                <FormItem>
                  <FormLabel>
                    {name === 'amount' && props.kind === 'create'
                      ? t('Contract CNY total (yuan)')
                      : labels[name]}
                  </FormLabel>
                  <FormControl>
                    <Input
                      {...field}
                      disabled={
                        props.disabled ||
                        (name === 'customer_ref' && Boolean(reference))
                      }
                      inputMode={name === 'amount' ? 'decimal' : undefined}
                      autoComplete='off'
                      maxLength={name === 'receipt_reference' ? 128 : 64}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
          ))}
          {props.kind === 'create' && (
            <FormField
              control={form.control}
              name='receiving_account'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Receiving account alias')}</FormLabel>
                  <Select
                    value={field.value}
                    onValueChange={(value) => field.onChange(value ?? '')}
                    disabled={props.disabled}
                  >
                    <FormControl>
                      <SelectTrigger>
                        <SelectValue
                          placeholder={t('Select a receiving account alias.')}
                        />
                      </SelectTrigger>
                    </FormControl>
                    <SelectContent>
                      {props.config.receiving_accounts.map((account) => (
                        <SelectItem key={account} value={account}>
                          {account}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  <FormMessage />
                </FormItem>
              )}
            />
          )}
        </div>
        {props.kind === 'activate' && (
          <p className='text-muted-foreground text-sm'>
            {t('Formal group')}: {props.config.formal_group || '—'}
          </p>
        )}
        <Button type='submit' disabled={props.disabled}>
          {titles[props.kind]}
        </Button>
      </form>
    </Form>
  )
}
