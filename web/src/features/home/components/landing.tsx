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
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { useStatus } from '@/hooks/use-status'
import { DEFAULT_SYSTEM_NAME } from '@/lib/constants'

import { ContactAccessDialog } from './contact-access-dialog'
import { LandingPreview } from './landing-preview'
import { LandingSections } from './landing-sections'

export function Landing(props: { isAuthenticated: boolean }) {
  const { t } = useTranslation()
  const { status, loading, error } = useStatus()
  const brandName = status?.system_name?.trim() || DEFAULT_SYSTEM_NAME
  const referralRegistrationEnabled =
    !loading &&
    !error &&
    !status?.self_use_mode_enabled &&
    status?.onboarding_signup_enabled === true &&
    status?.referral_registration_enabled === true
  return (
    <main className='supermoli-home' aria-label={t('SuperMoli platform')}>
      <section className='home-hero relative overflow-hidden pt-28 pb-12 lg:pt-36 lg:pb-20'>
        <div className='home-container relative grid items-center gap-12 lg:grid-cols-2 lg:gap-14'>
          <div className='min-w-0'>
            <p className='home-eyebrow'>{brandName.toUpperCase()}</p>
            <h1 className='mt-6 text-[clamp(2.25rem,3.6vw,3rem)] leading-[1.14] font-bold tracking-tight text-balance'>
              {t('AI models for your business,')}
              <br />
              <span className='text-primary'>
                {t('connected through one API.')}
              </span>
            </h1>
            <p className='text-muted-foreground mt-6 max-w-xl text-base leading-8'>
              {t(
                'Connect approved models with a unified API. Manage keys, usage and purchased quota in one place.'
              )}
            </p>
            <div className='mt-8 flex flex-wrap items-center gap-3'>
              {props.isAuthenticated ? (
                <Button size='lg' render={<Link to='/dashboard' />}>
                  {t('Go to Dashboard')} <span aria-hidden>↗</span>
                </Button>
              ) : (
                <ContactAccessDialog />
              )}
              <Button
                size='lg'
                variant='outline'
                render={<a href='#capabilities' />}
              >
                {t('Explore the platform')} <span aria-hidden>↓</span>
              </Button>
            </div>
            <p className='text-muted-foreground mt-5 max-w-lg text-xs leading-6'>
              {t(
                'Already invited? Open the activation link sent to your email.'
              )}
            </p>
            {!props.isAuthenticated && referralRegistrationEnabled && (
              <p className='mt-2 text-sm'>
                <Link
                  to='/activate'
                  className='text-primary font-medium underline underline-offset-4'
                >
                  {t('Have a referral code? Create an account')}
                </Link>
              </p>
            )}
          </div>
          <LandingPreview />
        </div>
      </section>
      <nav className='border-y' aria-label={t('Explore SuperMoli')}>
        <div className='home-container flex flex-wrap items-center justify-between gap-x-6 gap-y-2 py-4'>
          <a className='home-section-link' href='#capabilities'>
            {t('Model capabilities')} <span aria-hidden>↗</span>
          </a>
          <a className='home-section-link' href='#solutions'>
            {t('Solutions')} <span aria-hidden>↗</span>
          </a>
          <a className='home-section-link' href='#trust'>
            {t('Access and privacy')} <span aria-hidden>↗</span>
          </a>
        </div>
      </nav>
      <LandingSections />
      <section className='home-section home-cta border-t'>
        <div className='home-container flex flex-col items-start justify-between gap-7 md:flex-row md:items-center'>
          <div className='max-w-2xl'>
            <h2 className='home-heading'>
              {t('Bring your AI workflow to life.')}
            </h2>
            <p className='home-description'>
              {t(
                'Start a conversation about the models and account access your project needs.'
              )}
            </p>
          </div>
          <div className='shrink-0'>
            <ContactAccessDialog />
          </div>
        </div>
      </section>
    </main>
  )
}
