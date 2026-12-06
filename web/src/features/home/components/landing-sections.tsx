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
import {
  Activity,
  Check,
  FileText,
  Film,
  Image as ImageIcon,
  ListChecks,
  Lock,
  ShieldCheck,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Card, CardContent } from '@/components/ui/card'
import { useStatus } from '@/hooks/use-status'
import { DEFAULT_SYSTEM_NAME } from '@/lib/constants'
import { cn } from '@/lib/utils'

import { ContactAccessDialog } from './contact-access-dialog'

export function LandingSections() {
  const { t } = useTranslation()
  const { status } = useStatus()
  const brandName = status?.system_name?.trim() || DEFAULT_SYSTEM_NAME

  const trustCards = [
    {
      id: 'reliability',
      icon: Activity,
      title: t('Stable & reliable'),
      description: t(
        'Monitor request status, exceptions, and service health to support continuous operations.'
      ),
    },
    {
      id: 'security',
      icon: ShieldCheck,
      title: t('Data security'),
      description: t(
        'Reduce unauthorized access risk with API key protection, permissions, and account isolation.'
      ),
    },
    {
      id: 'privacy',
      icon: Lock,
      title: t('Privacy protection'),
      description: t(
        'Keep credentials private and confirm data handling terms before routing sensitive workloads.'
      ),
    },
    {
      id: 'traceability',
      icon: ListChecks,
      title: t('Traceable management'),
      description: t(
        'Track token usage, charged quota, and key administrative actions for clear reconciliation.'
      ),
    },
  ]

  const capabilities = [
    {
      id: 'text',
      icon: FileText,
      glowClass: 'home-cap-text',
      title: t('Text models'),
      description: t(
        'Language understanding, content generation, coding assistance, and reasoning workflows.'
      ),
      tags: [t('Chat'), t('Reasoning'), t('Code')],
    },
    {
      id: 'image',
      icon: ImageIcon,
      glowClass: 'home-cap-image',
      title: t('Image models'),
      description: t(
        'Image generation and editing for creative design and production content pipelines.'
      ),
      tags: [t('Generate'), t('Edit'), t('Design')],
    },
    {
      id: 'video',
      icon: Film,
      glowClass: 'home-cap-video',
      title: t('Video models'),
      description: t(
        'Multimodal video generation capabilities, subject to actual enabled channels.'
      ),
      tags: [t('Text-to-Video'), t('Image-to-Video'), t('Storyboard')],
    },
  ]

  const selfServiceItems = [
    {
      id: 'referral',
      text: t('Apply via referral code or invitation and activate your account'),
    },
    {
      id: 'topup',
      text: t('Top up online or redeem codes with automatic balance updates'),
    },
    {
      id: 'keys',
      text: t(
        'Choose approved models, create API keys, and test in one workspace'
      ),
    },
    {
      id: 'logs',
      text: t('Review usage logs, charged quota, and remaining balance anytime'),
    },
  ]

  const enterpriseItems = [
    {
      id: 'trial',
      text: t(
        'Business-led onboarding with controlled evaluation before formal purchase'
      ),
    },
    {
      id: 'procurement',
      text: t('Confirmed procurement quotes and dedicated quota allocation'),
    },
    {
      id: 'controls',
      text: t(
        'Separate API keys with per-key scopes, quota caps, and rate limits'
      ),
    },
    {
      id: 'audit',
      text: t('Usage reporting, billing reconciliation, and audit traceability'),
    },
  ]

  return (
    <>
      <section
        id='trust'
        className='home-section home-trust-section relative overflow-hidden border-t'
        aria-labelledby='trust-title'
      >
        <div className='home-container relative grid items-start gap-10 lg:grid-cols-[0.82fr_1.18fr] lg:gap-12'>
          <div className='max-w-md'>
            <p className='home-eyebrow'>
              {t('WHY {{brand}}', { brand: brandName.toUpperCase() })}
            </p>
            <h2 id='trust-title' className='home-heading'>
              {t('Stable · Secure · Private')}
            </h2>
            <p className='mt-3 text-lg font-medium'>
              {t('Reliable infrastructure for production AI applications')}
            </p>
            <p className='home-description'>
              {t(
                'From model invocation to account governance, stay focused on your product. Actual capabilities follow your enabled features and confirmed service terms.'
              )}
            </p>
          </div>
          <div className='grid gap-3.5 sm:grid-cols-2'>
            {trustCards.map((item) => {
              const Icon = item.icon
              return (
                <Card
                  key={item.id}
                  className='home-trust-card relative h-full overflow-hidden'
                >
                  <CardContent className='space-y-2.5 pt-6'>
                    <div
                      aria-hidden='true'
                      className='home-card-icon inline-flex size-9 items-center justify-center rounded-lg'
                    >
                      <Icon className='size-5' />
                    </div>
                    <h3 className='text-base font-semibold'>{item.title}</h3>
                    <p className='text-muted-foreground text-sm leading-relaxed'>
                      {item.description}
                    </p>
                  </CardContent>
                </Card>
              )
            })}
          </div>
        </div>
      </section>

      <section
        id='capabilities'
        className='home-section border-t'
        aria-labelledby='capabilities-title'
      >
        <div className='home-container'>
          <div className='flex flex-col items-start justify-between gap-4 md:flex-row md:items-end'>
            <div>
              <p className='home-eyebrow'>{t('Model capabilities')}</p>
              <h2 id='capabilities-title' className='home-heading'>
                {t('One interface for diverse creative and business workflows')}
              </h2>
              <p className='home-description'>
                {t(
                  'The homepage outlines capability areas; full model catalogs and applicable pricing are available to activated accounts.'
                )}
              </p>
            </div>
            <ContactAccessDialog
              triggerLabel={t('Inquire about available models')}
              triggerVariant='link'
              triggerClassName='home-text-link shrink-0'
            />
          </div>

          <div className='mt-8 grid gap-4 md:grid-cols-3'>
            {capabilities.map((item) => {
              const Icon = item.icon
              return (
                <Card
                  key={item.id}
                  className={cn(
                    'home-cap-card relative h-full overflow-hidden',
                    item.glowClass
                  )}
                >
                  <CardContent className='relative z-10 flex h-full flex-col pt-6'>
                    <div
                      aria-hidden='true'
                      className='home-card-icon inline-flex size-10 items-center justify-center rounded-xl'
                    >
                      <Icon className='size-5' />
                    </div>
                    <h3 className='mt-4 text-lg font-semibold'>{item.title}</h3>
                    <p className='text-muted-foreground mt-2 flex-1 text-sm leading-relaxed'>
                      {item.description}
                    </p>
                    <div className='mt-4 mb-5 flex flex-wrap gap-1.5'>
                      {item.tags.map((tag) => (
                        <span
                          key={tag}
                          className='home-cap-tag rounded-full px-2.5 py-0.5 text-[11px] font-medium'
                        >
                          {tag}
                        </span>
                      ))}
                    </div>
                    <div>
                      <ContactAccessDialog
                        triggerLabel={t('Inquire about model scope')}
                        triggerVariant='link'
                        triggerClassName='home-text-link'
                      />
                    </div>
                  </CardContent>
                </Card>
              )
            })}
          </div>
        </div>
      </section>

      <section
        id='solutions'
        className='home-section home-solutions-section border-t'
        aria-labelledby='solutions-title'
      >
        <div className='home-container'>
          <div>
            <p className='home-eyebrow'>{t('Service modes')}</p>
            <h2 id='solutions-title' className='home-heading'>
              {t('Two onboarding paths for different business scales')}
            </h2>
            <p className='home-description'>
              {t(
                'Unified model access with purchasing and governance options matched to your team.'
              )}
            </p>
          </div>

          <div className='mt-8 grid gap-5 md:grid-cols-2'>
            <Card className='home-service-card relative h-full overflow-hidden'>
              <CardContent className='relative z-10 flex h-full flex-col pt-7'>
                <div className='flex w-full items-center justify-between gap-3'>
                  <span className='home-service-index font-mono text-xs font-semibold tracking-widest'>
                    01
                  </span>
                  <span className='home-service-tag rounded-full px-3 py-1 text-xs font-medium'>
                    {t('Online top-up · Self-service')}
                  </span>
                </div>
                <h3 className='mt-6 text-2xl font-bold tracking-tight'>
                  {t('Self-service API')}
                </h3>
                <p className='text-muted-foreground mt-2 text-sm leading-relaxed'>
                  {t(
                    'Ideal for developers, small teams, AI products, and game studios.'
                  )}
                </p>
                <ul className='mt-5 mb-7 space-y-3 text-sm'>
                  {selfServiceItems.map((item) => (
                    <li
                      key={item.id}
                      className='text-muted-foreground flex items-start gap-2.5'
                    >
                      <Check
                        aria-hidden='true'
                        className='home-check-icon mt-0.5 size-4 shrink-0'
                      />
                      <span>{item.text}</span>
                    </li>
                  ))}
                </ul>
                <div className='mt-auto'>
                  <ContactAccessDialog
                    triggerLabel={t('Request an account')}
                    triggerClassName='home-btn-gradient rounded-full px-6'
                  />
                </div>
              </CardContent>
            </Card>

            <Card className='home-service-card home-service-card-enterprise relative h-full overflow-hidden'>
              <CardContent className='relative z-10 flex h-full flex-col pt-7'>
                <div className='flex w-full items-center justify-between gap-3'>
                  <span className='home-service-index font-mono text-xs font-semibold tracking-widest'>
                    02
                  </span>
                  <span className='home-service-tag rounded-full px-3 py-1 text-xs font-medium'>
                    {t('Business procurement · Enterprise controls')}
                  </span>
                </div>
                <h3 className='mt-6 text-2xl font-bold tracking-tight'>
                  {t('Enterprise API')}
                </h3>
                <p className='text-muted-foreground mt-2 text-sm leading-relaxed'>
                  {t(
                    'Built for organizations with sustained volume or dedicated procurement and governance needs.'
                  )}
                </p>
                <ul className='mt-5 mb-7 space-y-3 text-sm'>
                  {enterpriseItems.map((item) => (
                    <li
                      key={item.id}
                      className='text-muted-foreground flex items-start gap-2.5'
                    >
                      <Check
                        aria-hidden='true'
                        className='home-check-icon mt-0.5 size-4 shrink-0'
                      />
                      <span>{item.text}</span>
                    </li>
                  ))}
                </ul>
                <div className='mt-auto'>
                  <ContactAccessDialog
                    triggerLabel={t('Contact enterprise team')}
                    triggerClassName='home-btn-gradient rounded-full px-6'
                  />
                </div>
              </CardContent>
            </Card>
          </div>
        </div>
      </section>
    </>
  )
}
