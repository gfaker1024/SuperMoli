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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { StaticDataTable } from '@/components/data-table'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { SectionPageLayout } from '@/components/layout'
import { LoadingState } from '@/components/loading-state'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { TransferDialog } from '@/features/wallet/components/dialogs/transfer-dialog'
import { useAffiliate, useTopupInfo } from '@/features/wallet/hooks'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber, formatQuota, formatTimestamp } from '@/lib/format'

import { useReferralOverview } from './use-referral-overview'

export function Referrals() {
  const { t, i18n } = useTranslation()
  const [page, setPage] = useState(1)
  const [tab, setTab] = useState('registrations')
  const [transferOpen, setTransferOpen] = useState(false)
  const query = useReferralOverview(undefined, page)
  const { transferQuota, transferring } = useAffiliate({ fetchCode: false })
  const { topupInfo } = useTopupInfo()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const data = query.data
  const available = data?.available_quota ?? 0
  const compliance = topupInfo?.payment_compliance_confirmed === true
  const link = data?.code
    ? `${window.location.origin}/activate#referral=${encodeURIComponent(data.code)}`
    : ''
  const total =
    tab === 'registrations' ? (data?.total ?? 0) : (data?.settlement_total ?? 0)
  async function transfer(amount: number) {
    const success = await transferQuota(amount)
    if (success) await query.refetch()
    return success
  }
  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>{t('Referral Program')}</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <div className='mx-auto w-full max-w-7xl space-y-5'>
          {query.isPending && <LoadingState />}
          {query.isError && (
            <ErrorState
              description={t(query.error.message)}
              onRetry={() => void query.refetch()}
            />
          )}
          {data && !query.isError && (
            <>
              {!data.enabled && (
                <p role='status'>{t('Referral access disabled')}</p>
              )}
              {(data.enabled ||
                available > 0 ||
                (data.history_quota ?? 0) > 0) && (
                <>
                  <div className='grid min-w-0 gap-4 sm:grid-cols-2 xl:grid-cols-4'>
                    {[
                      [
                        t('Reward rate (%)'),
                        `${formatNumber((data.rebate_bps ?? 0) / 100, locale)}%`,
                      ],
                      [t('Invites'), formatNumber(data.total, locale)],
                      [t('Available Rewards'), formatQuota(available)],
                      [t('Total Earned'), formatQuota(data.history_quota ?? 0)],
                    ].map(([label, value]) => (
                      <Card key={label}>
                        <CardContent className='min-w-0 space-y-2 pt-6'>
                          <p className='text-muted-foreground text-sm'>
                            {label}
                          </p>
                          <p className='text-2xl font-semibold break-all tabular-nums'>
                            {value}
                          </p>
                        </CardContent>
                      </Card>
                    ))}
                  </div>
                  {data.enabled && (
                    <Card>
                      <CardHeader>
                        <CardTitle>
                          {t('Share your link and earn rewards')}
                        </CardTitle>
                      </CardHeader>
                      <CardContent className='space-y-4'>
                        <div className='grid min-w-0 gap-4 lg:grid-cols-2'>
                          <div className='min-w-0 space-y-2'>
                            <Label htmlFor='referral-code'>
                              {t('Referral code')}
                            </Label>
                            <div className='flex min-w-0 gap-2'>
                              <Input
                                id='referral-code'
                                value={data.code}
                                readOnly
                                className='min-w-0 font-mono'
                              />
                              <CopyButton
                                value={data.code}
                                tooltip={t('Copy code')}
                                variant='outline'
                                size='sm'
                                className='h-10'
                              >
                                <span className='hidden sm:inline'>
                                  {t('Copy code')}
                                </span>
                              </CopyButton>
                            </div>
                          </div>
                          <div className='min-w-0 space-y-2'>
                            <Label htmlFor='referral-link'>
                              {t('Referral link')}
                            </Label>
                            <div className='flex min-w-0 gap-2'>
                              <Input
                                id='referral-link'
                                value={link}
                                readOnly
                                className='min-w-0 font-mono'
                              />
                              <CopyButton
                                value={link}
                                tooltip={t('Copy referral link')}
                                variant='outline'
                                size='sm'
                                className='h-10'
                              >
                                <span className='hidden sm:inline'>
                                  {t('Copy referral link')}
                                </span>
                              </CopyButton>
                            </div>
                          </div>
                        </div>
                        <Alert
                          className='border-primary/20 bg-primary/5'
                          role='note'
                        >
                          <AlertTitle>{t('How it works')}</AlertTitle>
                          <AlertDescription>
                            <ol className='list-decimal space-y-1 pl-5'>
                              <li>
                                {t(
                                  'Share your referral code or link with new users.'
                                )}
                              </li>
                              <li>
                                {t(
                                  'Rewards use credited API quota, not the cash payment amount.'
                                )}
                              </li>
                              <li>
                                {t(
                                  'Only successful paid top-ups earn rewards. Redemption codes, gifts, trials and reward transfers are excluded.'
                                )}
                              </li>
                              <li>
                                {t(
                                  'Move affiliate rewards to your main balance'
                                )}
                              </li>
                            </ol>
                          </AlertDescription>
                        </Alert>
                        {!data.rewards_enabled && (
                          <p role='status'>
                            {t('Referral rewards are not enabled.')}
                          </p>
                        )}
                      </CardContent>
                    </Card>
                  )}
                  <Card>
                    <CardHeader>
                      <CardTitle>{t('Transfer to Balance')}</CardTitle>
                    </CardHeader>
                    <CardContent className='flex flex-wrap items-center justify-between gap-4'>
                      <div>
                        <p>
                          {t('Move affiliate rewards to your main balance')}
                        </p>
                        {available <= 0 && (
                          <p className='text-muted-foreground mt-2 text-sm'>
                            {t('No rewards available to transfer.')}
                          </p>
                        )}
                        {!compliance && (
                          <p className='text-muted-foreground text-sm'>
                            {t(
                              'Referral reward transfer is disabled until the administrator confirms compliance terms.'
                            )}
                          </p>
                        )}
                      </div>
                      <Button
                        disabled={
                          available <= 0 || !compliance || query.isFetching
                        }
                        onClick={() => setTransferOpen(true)}
                      >
                        {t('Transfer to Balance')}
                      </Button>
                    </CardContent>
                  </Card>
                  <Card>
                    <CardContent className='space-y-4 pt-6'>
                      <Tabs
                        value={tab}
                        onValueChange={(value) => {
                          setTab(value)
                          setPage(1)
                        }}
                      >
                        <TabsList>
                          <TabsTrigger value='registrations'>
                            {t('Referral registrations')}
                          </TabsTrigger>
                          <TabsTrigger value='settlements'>
                            {t('Reward history')}
                          </TabsTrigger>
                        </TabsList>
                      </Tabs>
                      {tab === 'registrations' ? (
                        <StaticDataTable
                          data={data.items}
                          getRowKey={(row) => row.id}
                          columns={[
                            {
                              id: 'user',
                              header: t('Email'),
                              cell: (row) => row.masked_email || '—',
                            },
                            {
                              id: 'earned',
                              header: t('Earned Rewards'),
                              cell: (row) => formatQuota(row.earned_quota ?? 0),
                            },
                            {
                              id: 'date',
                              header: t('Created At'),
                              cell: (row) => formatTimestamp(row.created_at),
                            },
                          ]}
                          emptyContent={<EmptyState className='min-h-32' />}
                        />
                      ) : (
                        <StaticDataTable
                          data={data.settlements ?? []}
                          getRowKey={(row) => row.id}
                          columns={[
                            {
                              id: 'kind',
                              header: t('Type'),
                              cell: (row) =>
                                t(
                                  row.kind === 'earn'
                                    ? 'Recharge reward'
                                    : 'Transfer to Balance'
                                ),
                            },
                            {
                              id: 'user',
                              header: t('Email'),
                              cell: (row) =>
                                row.kind === 'earn'
                                  ? row.masked_email || '—'
                                  : '—',
                            },
                            {
                              id: 'credited',
                              header: t('Credited API quota'),
                              cell: (row) =>
                                row.kind === 'earn'
                                  ? formatQuota(row.credited_quota)
                                  : '—',
                            },
                            {
                              id: 'rate',
                              header: t('Reward rate (%)'),
                              cell: (row) =>
                                row.kind === 'earn'
                                  ? `${formatNumber(row.rate_bps / 100, locale)}%`
                                  : '—',
                            },
                            {
                              id: 'amount',
                              header: t('Amount'),
                              cell: (row) => formatQuota(row.quota),
                            },
                            {
                              id: 'date',
                              header: t('Created At'),
                              cell: (row) => formatTimestamp(row.created_at),
                            },
                          ]}
                          emptyContent={<EmptyState className='min-h-32' />}
                        />
                      )}
                      <div className='flex flex-wrap gap-2'>
                        <Button
                          variant='outline'
                          disabled={page <= 1 || query.isFetching}
                          onClick={() => setPage(page - 1)}
                        >
                          {t('Previous')}
                        </Button>
                        <Button
                          variant='outline'
                          disabled={page * 10 >= total || query.isFetching}
                          onClick={() => setPage(page + 1)}
                        >
                          {t('Next')}
                        </Button>
                        <Button
                          variant='outline'
                          disabled={query.isFetching}
                          onClick={() => void query.refetch()}
                        >
                          {t('Refresh status')}
                        </Button>
                      </div>
                    </CardContent>
                  </Card>
                </>
              )}
            </>
          )}
          <TransferDialog
            open={transferOpen}
            onOpenChange={setTransferOpen}
            onConfirm={transfer}
            availableQuota={available}
            transferring={transferring}
          />
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
