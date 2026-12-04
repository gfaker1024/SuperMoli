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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getCoreRowModel, useReactTable } from '@tanstack/react-table'
import { useEffect, useRef, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { DataTablePagination, StaticDataTable } from '@/components/data-table'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { SectionPageLayout } from '@/components/layout'
import { LoadingState } from '@/components/loading-state'
import { Badge } from '@/components/ui/badge'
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
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { onboardingRequest } from '@/features/auth/onboarding/api'
import { formatTimestamp } from '@/lib/format'

import { listInvitations, type InvitationItem } from './api'
import { InvitationDetailDialog } from './detail-dialog'
import { IssueInvitationDialog } from './issue-dialog'

const filtersSchema = z.object({
  source: z
    .string()
    .trim()
    .refine(
      (v) => !v || /^[a-z0-9][a-z0-9_-]{0,63}$/.test(v),
      'Invalid parameters'
    ),
  state: z.enum(['', 'available', 'expired', 'revoked', 'used']),
})
const emptyRows: InvitationItem[] = []

export function InvitationManagement() {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [filters, setFilters] = useState({ source: '', state: '' })
  const [pagination, setPagination] = useState({ pageIndex: 0, pageSize: 10 })
  const [issueOpen, setIssueOpen] = useState(false)
  const [detail, setDetail] = useState('')
  const [revoke, setRevoke] = useState<InvitationItem | null>(null)
  const [failure, setFailure] = useState('')
  const abort = useRef<AbortController | null>(null)
  const pending = useRef(false)
  const form = useForm<z.infer<typeof filtersSchema>>({
    resolver: zodResolver(filtersSchema),
    defaultValues: { source: '', state: '' },
  })
  const labels = {
    available: t('Available'),
    expired: t('Expired'),
    revoked: t('Revoked'),
    used: t('Used'),
  }
  const list = useQuery({
    queryKey: ['onboarding', 'invitations', pagination.pageIndex, filters],
    queryFn: ({ signal }) =>
      listInvitations(
        pagination.pageIndex + 1,
        filters.source,
        filters.state,
        signal
      ),
    retry: false,
    gcTime: 0,
    meta: { errorToast: false },
  })
  const table = useReactTable({
    data: list.data?.items ?? emptyRows,
    columns: [],
    getCoreRowModel: getCoreRowModel(),
    manualPagination: true,
    rowCount: list.data?.total ?? 0,
    state: { pagination },
    onPaginationChange: setPagination,
  })
  const mutation = useMutation({
    mutationFn: async () => {
      if (!revoke) return
      abort.current = new AbortController()
      await onboardingRequest(
        `/api/onboarding/invites/${revoke.invite.id}/revoke`,
        {
          body: { reason_code: 'other' },
          admin: true,
          signal: abort.current.signal,
        }
      )
    },
    retry: false,
    gcTime: 0,
    meta: { errorToast: false },
    onSuccess: () => {
      setRevoke(null)
      setPagination({ pageIndex: 0, pageSize: 10 })
      void client.invalidateQueries({ queryKey: ['onboarding', 'invitations'] })
    },
    onError: (error) => setFailure(error.message),
    onSettled: () => {
      pending.current = false
    },
  })
  useEffect(() => () => abort.current?.abort(), [])
  return (
    <SectionPageLayout stackActionsOnMobile>
      <SectionPageLayout.Title>
        {t('Account invitations')}
      </SectionPageLayout.Title>
      <SectionPageLayout.Actions>
        <Button
          variant='outline'
          onClick={() => void list.refetch()}
          disabled={list.isFetching}
        >
          {t('Refresh')}
        </Button>
        <Button onClick={() => setIssueOpen(true)} disabled={!list.isSuccess}>
          {t('Issue account invitation')}
        </Button>
      </SectionPageLayout.Actions>
      <SectionPageLayout.Content>
        <div className='space-y-4'>
          <Form {...form}>
            <form
              onSubmit={form.handleSubmit((values) => {
                setFilters(values)
                setPagination({ pageIndex: 0, pageSize: 10 })
              })}
            >
              <FieldGroup className='items-end sm:flex-row'>
                <FormField
                  control={form.control}
                  name='source'
                  render={({ field }) => (
                    <FormItem className='w-full'>
                      <FormLabel>{t('Source ID')}</FormLabel>
                      <FormControl>
                        <Input {...field} />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name='state'
                  render={({ field }) => (
                    <FormItem className='w-full'>
                      <FormLabel>{t('Status')}</FormLabel>
                      <FormControl>
                        <NativeSelect {...field}>
                          <NativeSelectOption value=''>
                            {t('All')}
                          </NativeSelectOption>
                          {Object.entries(labels).map(([value, label]) => (
                            <NativeSelectOption value={value} key={value}>
                              {label}
                            </NativeSelectOption>
                          ))}
                        </NativeSelect>
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
                <Button variant='outline' type='submit'>
                  {t('Filter')}
                </Button>
              </FieldGroup>
            </form>
          </Form>
          {list.isPending && <LoadingState />}
          {list.isError && (
            <ErrorState
              description={t(list.error.message)}
              onRetry={() => void list.refetch()}
            />
          )}
          {list.isSuccess && (
            <>
              <StaticDataTable
                data={list.data.items}
                getRowKey={(row) => row.invite.id}
                emptyContent={<EmptyState title={t('No invitations found')} />}
                columns={[
                  {
                    id: 'email',
                    header: t('Email'),
                    cell: (row) => (
                      <span className='break-all'>{row.invite.email}</span>
                    ),
                  },
                  {
                    id: 'source',
                    header: t('Source ID'),
                    cell: (row) => (
                      <span className='break-all'>{row.invite.source_id}</span>
                    ),
                  },
                  {
                    id: 'state',
                    header: t('Status'),
                    cell: (row) => (
                      <Badge variant='outline'>{labels[row.state]}</Badge>
                    ),
                  },
                  {
                    id: 'expiry',
                    header: t('Expiration time'),
                    cell: (row) => formatTimestamp(row.invite.expires_at),
                  },
                  {
                    id: 'actions',
                    header: t('Actions'),
                    cell: (row) => (
                      <div className='flex flex-wrap gap-2'>
                        <Button
                          variant='outline'
                          size='sm'
                          onClick={() => setDetail(row.invite.id)}
                          aria-label={`${t('Invitation details')}: ${row.invite.email}`}
                        >
                          {t('Details')}
                        </Button>
                        <Button
                          variant='outline'
                          size='sm'
                          onClick={() => {
                            setFailure('')
                            setRevoke(row)
                          }}
                          disabled={row.state !== 'available'}
                          aria-label={`${t('Revoke')}: ${row.invite.email}`}
                        >
                          {t('Revoke')}
                        </Button>
                      </div>
                    ),
                  },
                ]}
              />
              <DataTablePagination table={table} compact />
            </>
          )}
        </div>
        {issueOpen && (
          <IssueInvitationDialog onClose={() => setIssueOpen(false)} />
        )}
        {detail && (
          <InvitationDetailDialog id={detail} onClose={() => setDetail('')} />
        )}
        <ConfirmDialog
          open={Boolean(revoke)}
          onOpenChange={(open) => {
            if (!open && !mutation.isPending) setRevoke(null)
          }}
          title={t('Revoke invitation')}
          desc={
            failure
              ? t(failure)
              : t('Revoking this invitation prevents account activation.')
          }
          destructive
          isLoading={mutation.isPending}
          confirmText={t('Revoke')}
          handleConfirm={() => {
            if (!pending.current) {
              pending.current = true
              mutation.mutate()
            }
          }}
        />
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
