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
import { lazy, Suspense } from 'react'
import { useTranslation } from 'react-i18next'

import { SectionPageLayout } from '@/components/layout'
import { LoadingState } from '@/components/loading-state'
import { EnterpriseTrialDialog } from '@/features/enterprise-trials/admin-dialog'
import { ReferralPanel } from '@/features/referrals/panel'

import { UsersDeleteDialog } from './components/users-delete-dialog'
import { UsersMutateDrawer } from './components/users-mutate-drawer'
import { UsersPrimaryButtons } from './components/users-primary-buttons'
import { UsersProvider, useUsers } from './components/users-provider'
import { UsersTable } from './components/users-table'

const CorporatePurchaseDialog = lazy(
  () => import('@/features/corporate-purchases/admin-dialog')
)

function UsersContent() {
  const { t } = useTranslation()
  const { open, setOpen, currentRow, triggerRefresh } = useUsers()

  return (
    <>
      <SectionPageLayout fixedContent>
        <SectionPageLayout.Title>{t('Users')}</SectionPageLayout.Title>
        <SectionPageLayout.Actions>
          <UsersPrimaryButtons />
        </SectionPageLayout.Actions>
        <SectionPageLayout.Content>
          <UsersTable />
        </SectionPageLayout.Content>
      </SectionPageLayout>

      <UsersMutateDrawer
        open={open === 'create' || open === 'update'}
        onOpenChange={(isOpen) => !isOpen && setOpen(null)}
        currentRow={open === 'update' ? currentRow || undefined : undefined}
      />
      <UsersDeleteDialog />
      {open === 'referral' && currentRow && (
        <ReferralPanel
          userId={currentRow.id}
          username={currentRow.username}
          onClose={() => setOpen(null)}
        />
      )}
      {open === 'corporate-purchases' && currentRow && (
        <Suspense fallback={<LoadingState />}>
          <CorporatePurchaseDialog
            userId={currentRow.id}
            username={currentRow.username}
            onClose={() => setOpen(null)}
            onSuccess={triggerRefresh}
          />
        </Suspense>
      )}
      {open === 'enterprise-trial' && currentRow && (
        <EnterpriseTrialDialog
          key={currentRow.id}
          userId={currentRow.id}
          username={currentRow.username}
          onClose={() => setOpen(null)}
          onSuccess={triggerRefresh}
        />
      )}
    </>
  )
}

export function Users() {
  return (
    <UsersProvider>
      <UsersContent />
    </UsersProvider>
  )
}
