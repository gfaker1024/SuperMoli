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
import { Globe, Layers, ReceiptText, ShieldCheck } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { useStatus } from '@/hooks/use-status'
import { DEFAULT_SYSTEM_NAME } from '@/lib/constants'
import { getLobeIcon } from '@/lib/lobe-icon'

import { ContactAccessDialog } from './contact-access-dialog'
import { LandingPreview } from './landing-preview'
import { LandingSections } from './landing-sections'

const ECOSYSTEM_BRANDS = [
  { id: 'openai', iconId: 'OpenAI', name: 'OpenAI' },
  { id: 'claude', iconId: 'Claude', name: 'Claude' },
  { id: 'gemini', iconId: 'Gemini', name: 'Gemini' },
  { id: 'deepseek', iconId: 'DeepSeek', name: 'DeepSeek' },
  { id: 'qwen', iconId: 'Qwen', name: 'Qwen' },
  { id: 'midjourney', iconId: 'Midjourney', name: 'Midjourney' },
  { id: 'runway', iconId: 'Runway', name: 'Runway' },
  { id: 'luma', iconId: 'Luma', name: 'Luma' },
  { id: 'kling', iconId: 'Kling', name: 'Kling' },
  { id: 'stability', iconId: 'Stability', name: 'Stability AI' },
]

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

  const heroFeatures = [
    {
      id: 'aggregation',
      icon: Globe,
      title: t('Global model aggregation'),
      description: t('Unified access to multiple model types'),
    },
    {
      id: 'unified-api',
      icon: Layers,
      title: t('Unified API'),
      description: t('Lower integration and maintenance cost'),
    },
    {
      id: 'stability',
      icon: ShieldCheck,
      title: t('Stable and secure'),
      description: t('Built for reliability and access control'),
    },
    {
      id: 'billing',
      icon: ReceiptText,
      title: t('Transparent billing'),
      description: t('Clear usage and traceable quota'),
    },
  ]

  return (
    <main className='supermoli-home' aria-label={t('SuperMoli platform')}>
      <section className='home-hero relative overflow-hidden pt-20 pb-7 lg:pt-24 lg:pb-8'>
        <div className='home-container relative z-10 grid items-center gap-8 lg:grid-cols-[0.9fr_1.1fr] lg:gap-10'>
          <div className='min-w-0'>
            <p className='home-eyebrow home-eyebrow-line'>
              {brandName.toUpperCase()}
            </p>
            <h1 className='mt-5 text-[clamp(2.25rem,3.65vw,3.35rem)] leading-[1.16] font-bold tracking-tight text-balance'>
              {t('Global AI models,')}
              <br />
              <span className='home-headline-accent'>
                {t('connected through one API.')}
              </span>
            </h1>
            <p className='text-muted-foreground mt-5 max-w-lg text-base leading-8'>
              {t(
                'Connect approved text, image, and video models through a unified API. Manage keys, usage, and purchased quota in one place.'
              )}
            </p>
            <div className='mt-7 flex flex-wrap items-center gap-3.5'>
              {props.isAuthenticated ? (
                <Button
                  size='lg'
                  className='home-btn-gradient h-auto min-h-11 rounded-full px-6 py-3'
                  render={<Link to='/dashboard' />}
                >
                  {t('Go to Dashboard')} <span aria-hidden='true'>→</span>
                </Button>
              ) : (
                <ContactAccessDialog triggerClassName='home-btn-gradient rounded-full px-6' />
              )}
              <Button
                size='lg'
                variant='outline'
                className='home-btn-outline h-auto min-h-11 rounded-full px-6 py-3'
                render={<a href='#capabilities' />}
              >
                {t('Explore the platform')}{' '}
                <span aria-hidden='true' className='home-arrow-accent'>
                  ↓
                </span>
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

        {/* Hero bottom 4-pillar feature strip */}
        <div className='home-container relative z-10 mt-8 lg:mt-10'>
          <div className='home-hero-features grid grid-cols-2 gap-y-5 lg:grid-cols-4'>
            {heroFeatures.map((item) => {
              const Icon = item.icon
              return (
                <div
                  key={item.id}
                  className='home-feature-mini flex items-center gap-3.5'
                >
                  <span
                    aria-hidden='true'
                    className='home-icon-ring grid size-11 shrink-0 place-items-center rounded-full sm:size-12'
                  >
                    <Icon className='size-5' />
                  </span>
                  <div className='min-w-0'>
                    <strong className='block text-sm font-semibold sm:text-[15px]'>
                      {item.title}
                    </strong>
                    <small className='text-muted-foreground mt-0.5 block text-xs'>
                      {item.description}
                    </small>
                  </div>
                </div>
              )
            })}
          </div>
        </div>
      </section>

      {/* Model ecosystem marquee strip */}
      <section
        className='home-partner-strip overflow-hidden border-y'
        aria-label={t('Model ecosystem showcase')}
      >
        <div className='home-container home-partner-inner py-3.5'>
          <span className='text-muted-foreground text-xs'>
            {t(
              'Sample model ecosystem · Actual availability depends on account configuration'
            )}
          </span>
          <div
            className='home-partner-marquee min-w-0 overflow-hidden'
            aria-label={t('Supported model ecosystem examples')}
          >
            <div className='home-partner-track'>
              <div className='home-partner-logos'>
                {ECOSYSTEM_BRANDS.map((brand) => (
                  <span key={brand.id} className='home-partner-item'>
                    <span aria-hidden='true' className='home-partner-logo'>
                      {getLobeIcon(brand.iconId, 16)}
                    </span>
                    {brand.name}
                  </span>
                ))}
              </div>
              <div className='home-partner-logos' aria-hidden='true'>
                {ECOSYSTEM_BRANDS.map((brand) => (
                  <span key={`${brand.id}-dup`} className='home-partner-item'>
                    <span className='home-partner-logo'>
                      {getLobeIcon(brand.iconId, 16)}
                    </span>
                    {brand.name}
                  </span>
                ))}
              </div>
            </div>
          </div>
          <a
            className='home-text-link shrink-0 whitespace-nowrap'
            href='#capabilities'
          >
            {t('Explore model capabilities')} <span aria-hidden='true'>→</span>
          </a>
        </div>
      </section>

      <LandingSections />

      <section id='contact' className='home-section pt-4 pb-16'>
        <div className='home-container'>
          <div className='home-cta-band relative flex flex-col items-start justify-between gap-6 overflow-hidden rounded-[18px] border p-7 sm:p-9 md:flex-row md:items-center'>
            <div className='relative z-10 max-w-2xl'>
              <h2 className='text-2xl font-bold tracking-tight sm:text-[26px]'>
                {t('Connect global models and unlock greater possibilities.')}
              </h2>
              <p className='text-muted-foreground mt-2 text-sm leading-relaxed'>
                {t(
                  'Contact the team to learn about account access and supported model plans.'
                )}
              </p>
            </div>
            <div className='relative z-10 shrink-0'>
              <ContactAccessDialog triggerClassName='home-btn-gradient rounded-full px-6' />
            </div>
          </div>
        </div>
      </section>
    </main>
  )
}
