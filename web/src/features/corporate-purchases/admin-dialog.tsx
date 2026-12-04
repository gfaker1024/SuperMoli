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
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { CopyButton } from '@/components/copy-button'
import { Dialog } from '@/components/dialog'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { SecureVerificationDialog } from '@/features/auth/secure-verification'
import { useAuthStore } from '@/stores/auth-store'

import {
  purchaseRequest,
  PurchaseError,
  type Admission,
  type Purchase,
  type PurchaseConfig,
  type PurchasePage,
} from './api'
import { PurchaseDetails, PurchaseReviewDetails } from './purchase-details'
import { PurchaseForm } from './purchase-form'
import { PurchaseList } from './purchase-list'
import { usePurchaseOperation } from './use-purchase-operation'

export default function CorporatePurchaseDialog(props: {
  userId: number
  username: string
  onClose: () => void
  onSuccess?: () => void
}) {
  const auth = useAuthStore((state) => state.auth)
  const { t } = useTranslation()
  if (!auth.user || auth.user.role < 10 || !auth.session) {
    return (
      <Dialog
        open
        onOpenChange={(open) => !open && props.onClose()}
        title={t('Enterprise purchases')}
      >
        <p>{t('Permission denied')}</p>
      </Dialog>
    )
  }
  return (
    <PurchaseWorkspace
      key={`${auth.user.id}:${auth.session.sid}:${props.userId}`}
      {...props}
      actorId={auth.user.id}
      sessionId={auth.session.sid}
    />
  )
}

function PurchaseWorkspace(props: {
  userId: number
  username: string
  actorId: number
  sessionId: string
  onClose: () => void
  onSuccess?: () => void
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [page, setPage] = useState(1)
  const [selected, setSelected] = useState<string | null>(null)
  const [creating, setCreating] = useState(false)
  const prefix = [
    'corporate-purchases',
    props.actorId,
    props.sessionId,
    props.userId,
  ]
  const readOptions = {
    retry: false,
    gcTime: 0,
    refetchOnWindowFocus: false,
    meta: { errorToast: false },
  } as const
  const config = useQuery({
    ...readOptions,
    queryKey: [...prefix, 'config'],
    queryFn: ({ signal }) =>
      purchaseRequest<PurchaseConfig>('/config', { signal }),
  })
  const list = useQuery({
    ...readOptions,
    queryKey: [...prefix, 'list', page],
    queryFn: ({ signal }) =>
      purchaseRequest<PurchasePage>(
        `?user_id=${props.userId}&p=${page}&page_size=10`,
        { signal }
      ),
    enabled: Boolean(config.data) && !config.isError,
  })
  const detail = useQuery({
    ...readOptions,
    queryKey: [...prefix, 'detail', selected],
    queryFn: ({ signal }) =>
      purchaseRequest<Purchase>(`/${selected}`, { signal }),
    enabled: Boolean(selected),
  })
  const admission = useQuery({
    ...readOptions,
    queryKey: [...prefix, 'admission', selected],
    queryFn: ({ signal }) =>
      purchaseRequest<Admission>(`/${selected}/admission`, { signal }),
    enabled: Boolean(selected),
  })
  const operation = usePurchaseOperation({
    actorId: props.actorId,
    sessionId: props.sessionId,
    userId: props.userId,
    onComplete: (order) => {
      if (order) setSelected(order.id)
      setCreating(false)
      void client.invalidateQueries({ queryKey: prefix })
      props.onSuccess?.()
    },
  })
  useEffect(() => {
    if (operation.intent?.purchaseId) setSelected(operation.intent.purchaseId)
  }, [operation.intent?.purchaseId])
  const busy = operation.busy
  const order = detail.isError ? undefined : detail.data
  const overview = admission.isError ? undefined : admission.data
  const formal = overview?.admission.state === 'formal'
  const readError =
    config.error ?? list.error ?? detail.error ?? admission.error
  const unavailable =
    readError instanceof PurchaseError && readError.status === 404
  const enabled =
    Boolean(
      config.data?.payment_ready && config.data.receiving_accounts.length
    ) &&
    !readError &&
    !operation.blocked &&
    !busy
  const review = operation.review
  const titles = {
    create: t('Create purchase quote'),
    confirm: t('Confirm bank receipt'),
    activate: t('Activate formal access'),
    cancel: t('Cancel purchase quote'),
  }
  const descriptions = {
    create: t(
      'Save this immutable contract quote? This does not credit the wallet.'
    ),
    confirm: t(
      'Verify the actual full bank receipt against this frozen quote before continuing. This credits native quota once.'
    ),
    activate: t(
      'Formal activation does not credit funds. Unused trial quota will not be transferred to the wallet.'
    ),
    cancel: t(
      'Cancel this pending quote? This does not refund or delete a confirmed receipt.'
    ),
  }
  let status = t('Admission status unavailable')
  if (overview) {
    status = formal
      ? t('Formal access active')
      : t('Receipt confirmed — awaiting formal access')
  }
  if (order?.status === 'pending') status = t('Awaiting bank receipt')
  if (order?.status === 'cancelled') status = t('Cancelled')
  return (
    <>
      <Dialog
        open={!operation.verification.isActive && !review}
        onOpenChange={(open) => {
          if (!open && !busy) props.onClose()
        }}
        title={t('Enterprise purchases')}
        description={`${props.username} · #${props.userId}`}
        contentClassName='sm:max-w-3xl'
      >
        <div className='flex min-w-0 flex-col gap-5'>
          <p className='text-muted-foreground text-sm'>
            {t(
              'Contract quotes use CNY receipts and native API quota. No automatic exchange or second wallet.'
            )}
          </p>
          {(config.isPending || list.isPending) && !readError && (
            <LoadingState />
          )}
          {readError && (
            <ErrorState
              description={
                unavailable
                  ? t('Enterprise purchases are disabled.')
                  : t(
                      'Unable to verify the purchase. Check the original operation before retrying.'
                    )
              }
              onRetry={() => {
                void client.invalidateQueries({ queryKey: prefix })
              }}
            />
          )}
          {operation.blocked && (
            <Alert variant='destructive'>
              <AlertDescription>
                {t(
                  'Operation storage is unavailable. Do not submit a new payment operation.'
                )}
              </AlertDescription>
            </Alert>
          )}
          {operation.error && (
            <Alert variant='destructive'>
              <AlertDescription role='alert'>
                {t(operation.error)}
              </AlertDescription>
            </Alert>
          )}
          {operation.intent && (
            <Alert>
              <AlertDescription className='flex flex-col gap-2'>
                <p>
                  {t(
                    'An unresolved operation is saved. Check it before making changes.'
                  )}
                </p>
                <div className='flex min-w-0 items-center gap-2'>
                  <span className='min-w-0 break-all'>
                    {operation.intent.operation}
                  </span>
                  <CopyButton
                    value={operation.intent.operation}
                    aria-label={t('Copy operation ID')}
                  />
                </div>
                <Button
                  variant='outline'
                  disabled={busy}
                  onClick={() => void operation.recover()}
                >
                  {t('Check original operation')}
                </Button>
              </AlertDescription>
            </Alert>
          )}
          {config.data && !config.data.payment_ready && (
            <p role='status'>
              {t(
                'Payment prerequisites are not configured. Read-only access remains available.'
              )}
            </p>
          )}
          {config.data && !config.data.receiving_accounts.length && (
            <p role='status'>
              {t('No receiving account alias is configured.')}
            </p>
          )}
          {config.data && list.data && !list.isError && (
            <>
              <div className='flex flex-wrap gap-2'>
                <Button
                  disabled={!enabled}
                  onClick={() => {
                    setCreating(true)
                    setSelected(null)
                  }}
                >
                  {t('Create purchase quote')}
                </Button>
                <Button
                  variant='outline'
                  disabled={busy || list.isFetching}
                  onClick={() =>
                    void client.invalidateQueries({ queryKey: prefix })
                  }
                >
                  {t('Refresh status')}
                </Button>
              </div>
              {!creating && (
                <PurchaseList
                  data={list.data}
                  page={page}
                  disabled={busy}
                  onPage={setPage}
                  onSelect={(id) => {
                    setSelected(id)
                    setCreating(false)
                  }}
                />
              )}
              {creating && (
                <section className='flex flex-col gap-4'>
                  <h3 className='font-semibold'>
                    {t('Create purchase quote')}
                  </h3>
                  <p className='text-muted-foreground text-sm'>
                    {t(
                      'Only approved enterprise accounts are eligible. Creating a quote does not credit the wallet.'
                    )}
                  </p>
                  <PurchaseForm
                    kind='create'
                    userId={props.userId}
                    config={config.data}
                    disabled={!enabled}
                    onSubmit={(body) => void operation.prepare('create', body)}
                  />
                  <Button
                    variant='ghost'
                    disabled={busy}
                    onClick={() => setCreating(false)}
                  >
                    {t('Back')}
                  </Button>
                </section>
              )}
            </>
          )}
          {selected && (detail.isPending || admission.isPending) && (
            <LoadingState />
          )}
          {order && (
            <section className='flex flex-col gap-5 border-t pt-4'>
              <h3 className='font-semibold'>{order.business_no}</h3>
              <PurchaseDetails order={order} />
              <p role='status' className='font-medium'>
                {status}
              </p>
              {formal && (
                <p className='text-sm break-all'>
                  {t('Successful top-up order')}:{' '}
                  {overview?.admission.conversion_ref}
                </p>
              )}
              {config.data && order.status === 'pending' && (
                <>
                  <PurchaseForm
                    key={`${order.id}-confirm`}
                    kind='confirm'
                    userId={props.userId}
                    config={config.data}
                    order={order}
                    disabled={!enabled}
                    onSubmit={(body) =>
                      void operation.prepare('confirm', body, order.id)
                    }
                  />
                  <Button
                    variant='outline'
                    disabled={busy || operation.blocked || Boolean(readError)}
                    onClick={() =>
                      void operation.prepare('cancel', {}, order.id)
                    }
                  >
                    {t('Cancel purchase quote')}
                  </Button>
                </>
              )}
              {config.data &&
                order.status === 'confirmed' &&
                overview &&
                !formal && (
                  <>
                    <p className='text-muted-foreground text-sm'>
                      {t(
                        'End this trial now? Unused trial quota will not be transferred to the wallet. Purchased quota is accounted for separately.'
                      )}
                    </p>
                    {!config.data.formal_group && (
                      <p role='status'>
                        {t('No valid formal group is configured.')}
                      </p>
                    )}
                    <PurchaseForm
                      key={`${order.id}-${overview.admission.customer_ref}-activate`}
                      kind='activate'
                      userId={props.userId}
                      config={config.data}
                      order={order}
                      admission={overview}
                      disabled={!enabled || !config.data.formal_group}
                      onSubmit={(body) =>
                        void operation.prepare('activate', body, order.id)
                      }
                    />
                  </>
                )}
            </section>
          )}
        </div>
      </Dialog>
      {review && (
        <ConfirmDialog
          open={!operation.verification.isActive}
          onOpenChange={(open) => {
            if (!open && !busy) operation.setReview(null)
          }}
          title={titles[review.kind]}
          desc={descriptions[review.kind]}
          confirmText={t('Confirm')}
          handleConfirm={() => void operation.submit()}
          isLoading={busy}
        >
          <PurchaseReviewDetails
            review={review}
            userId={props.userId}
            order={order}
          />
        </ConfirmDialog>
      )}
      <SecureVerificationDialog {...operation.verification.dialogProps} />
    </>
  )
}
