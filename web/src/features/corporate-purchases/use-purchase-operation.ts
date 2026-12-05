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
import { useMutation } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { useSecureVerification } from '@/features/auth/secure-verification'
import type { VerificationOperation } from '@/features/auth/secure-verification/types'
import { toIntlLocale } from '@/i18n/languages'
import { formatCNYFen } from '@/lib/currency'
import { useAuthStore } from '@/stores/auth-store'

import {
  purchaseRequest,
  PurchaseError,
  type Action,
  type Purchase,
  type PurchaseBody,
} from './api'
import {
  fingerprint,
  intentKey,
  readIntent,
  reconcileIntent,
  type PurchaseIntent,
  type PurchaseReview,
} from './intent'

export function usePurchaseOperation(props: {
  actorId: number
  sessionId: string
  userId: number
  onComplete: (order?: Purchase) => void
}) {
  const { t, i18n } = useTranslation()
  const key = intentKey(props.actorId, props.userId)
  const [initial] = useState(() => {
    try {
      return { intent: readIntent(key), blocked: false }
    } catch {
      return { intent: null, blocked: true }
    }
  })
  const [intent, setIntent] = useState<PurchaseIntent | null>(initial.intent)
  const [review, setReview] = useState<PurchaseReview | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const verification = useSecureVerification()
  const running = useRef(false)
  const lifetime = useRef(new AbortController())
  useEffect(() => {
    const controller = new AbortController()
    lifetime.current = controller
    return () => controller.abort()
  }, [])
  const mutation = useMutation({
    mutationFn: (input: { review: PurchaseReview; proof?: string }) =>
      purchaseRequest(
        input.review.kind === 'create'
          ? ''
          : `/${input.review.purchaseId}/${input.review.kind}`,
        {
          body: input.review.body,
          operation: input.review.intent.operation,
          proof: input.proof,
          signal: lifetime.current.signal,
        }
      ),
    retry: false,
    gcTime: 0,
    meta: { errorToast: false },
  })

  function assertIdentity() {
    const auth = useAuthStore.getState().auth
    if (
      lifetime.current.signal.aborted ||
      auth.user?.id !== props.actorId ||
      auth.session?.sid !== props.sessionId ||
      auth.user.role < 10
    ) {
      throw new Error('Purchase identity changed')
    }
  }
  function finish(order?: Purchase) {
    // Storage errors must keep the operation blocked; never silently abandon an intent.
    sessionStorage.removeItem(key)
    setIntent(null)
    setReview(null)
    props.onComplete(order)
  }
  async function prepare(
    kind: Action,
    body: PurchaseBody,
    purchaseId?: string
  ) {
    if (running.current || initial.blocked) return
    running.current = true
    setBusy(true)
    setError('')
    try {
      assertIdentity()
      const existing = readIntent(key)
      if (existing) {
        const result = await reconcileIntent(
          existing,
          props.userId,
          lifetime.current.signal
        )
        assertIdentity()
        if (result) {
          finish(result)
          return
        }
      }
      const digest = await fingerprint(body)
      if (
        existing &&
        (existing.kind !== kind ||
          existing.purchaseId !== purchaseId ||
          existing.fingerprint !== digest)
      ) {
        setError('Resume the original operation with the same fields.')
        return
      }
      const next: PurchaseIntent = existing ?? {
        version: 1,
        kind,
        purchaseId,
        fingerprint: digest,
        operation: crypto.randomUUID().replaceAll('-', ''),
      }
      assertIdentity()
      setReview({ kind, body, purchaseId, intent: next })
    } catch {
      setError(
        'Unable to verify the purchase. Check the original operation before retrying.'
      )
    } finally {
      running.current = false
      setBusy(false)
    }
  }
  async function recover() {
    if (running.current || !intent) return
    running.current = true
    setBusy(true)
    setError('')
    try {
      assertIdentity()
      const result = await reconcileIntent(
        intent,
        props.userId,
        lifetime.current.signal
      )
      assertIdentity()
      if (result) finish(result)
      else {
        setError(
          'No committed result found. Re-enter the original fields to resume this operation.'
        )
      }
    } catch {
      setError(
        'Unable to verify the purchase. Check the original operation before retrying.'
      )
    } finally {
      running.current = false
      setBusy(false)
    }
  }
  async function submit() {
    if (running.current || !review || initial.blocked) return
    running.current = true
    setBusy(true)
    setError('')
    let retrying = true
    let submitted = false
    try {
      assertIdentity()
      const persisted = readIntent(key)
      retrying = Boolean(persisted)
      if (persisted) {
        if (persisted.operation !== review.intent.operation) {
          throw new Error('Purchase intent changed')
        }
        const result = await reconcileIntent(
          persisted,
          props.userId,
          lifetime.current.signal
        )
        assertIdentity()
        if (result) {
          finish(result)
          return
        }
      }
      let request: VerificationOperation | undefined
      if (review.kind === 'confirm' && review.purchaseId) {
        request = {
          scope: 'admin.corporate_purchase.confirm',
          context: {
            purchase_id: review.purchaseId,
            operation_id: review.intent.operation,
            paid_cny_fen: Number(review.body.paid_cny_fen),
            receiving_account: String(review.body.receiving_account),
            receipt_reference: String(review.body.receipt_reference),
          },
        }
      }
      if (review.kind === 'activate' && review.purchaseId) {
        request = {
          scope: 'admin.corporate_purchase.activate',
          context: {
            purchase_id: review.purchaseId,
            operation_id: review.intent.operation,
            user_id: props.userId,
            customer_ref: String(review.body.customer_ref),
            formal_group: String(review.body.formal_group),
          },
        }
      }
      const proof = request
        ? await verification.requestVerification({
            ...request,
            title:
              review.kind === 'confirm'
                ? t('Confirm bank receipt')
                : t('Activate formal access'),
            description:
              review.kind === 'confirm'
                ? `${t('User ID')} #${props.userId} · ${review.purchaseId} · ${formatCNYFen(Number(review.body.paid_cny_fen), toIntlLocale(i18n.language))} · ${review.body.receiving_account} · ${review.body.receipt_reference}`
                : `${t('User ID')} #${props.userId} · ${review.purchaseId} · ${review.body.customer_ref} · ${review.body.formal_group}`,
          })
        : undefined
      if (request && !proof) return
      assertIdentity()
      sessionStorage.setItem(key, JSON.stringify(review.intent))
      setIntent(review.intent)
      submitted = true
      const result = await mutation.mutateAsync({
        review,
        proof: proof?.proof_token,
      })
      assertIdentity()
      finish(review.kind === 'activate' ? undefined : (result as Purchase))
    } catch (error) {
      // An explicit rejection of this first request proves it did not commit.
      // Never discard an earlier unknown attempt on a later retry's rejection.
      if (
        !retrying &&
        submitted &&
        error instanceof PurchaseError &&
        [400, 403, 409].includes(error.status)
      ) {
        sessionStorage.removeItem(key)
        setIntent(null)
        setError('Operation failed')
        return
      }
      setError(
        'Unable to verify the purchase. Check the original operation before retrying.'
      )
    } finally {
      running.current = false
      setBusy(false)
      setReview(null)
      mutation.reset()
    }
  }
  return {
    intent,
    review,
    setReview,
    error,
    busy,
    blocked: initial.blocked,
    prepare,
    submit,
    recover,
    verification,
  }
}
