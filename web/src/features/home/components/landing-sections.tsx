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
import { useTranslation } from 'react-i18next'

import { Card, CardContent } from '@/components/ui/card'

export function LandingSections() {
  const { t } = useTranslation()
  const capabilities = [
    {
      mark: '01',
      title: t('Unified API access'),
      description: t('Connect approved models through familiar API protocols.'),
    },
    {
      mark: '02',
      title: t('API key management'),
      description: t(
        'Create and revoke keys, with limits suited to each integration.'
      ),
    },
    {
      mark: '03',
      title: t('Usage you can trace'),
      description: t('Review model usage and charged quota in the console.'),
    },
    {
      mark: '04',
      title: t('Business-led onboarding'),
      description: t(
        'Agree on account access and purchasing terms with the business team.'
      ),
    },
  ]
  return (
    <>
      <section
        id='capabilities'
        className='home-section border-t'
        aria-labelledby='capabilities-title'
      >
        <div className='home-container'>
          <p className='home-eyebrow'>SUPERMOLI / API</p>
          <h2 id='capabilities-title' className='home-heading'>
            {t('Model capabilities')}
          </h2>
          <p className='home-description'>
            {t(
              'Build around your workflow. Choose models after confirming account access and service terms.'
            )}
          </p>
          <div className='mt-9 grid gap-4 sm:grid-cols-2 lg:grid-cols-4'>
            {capabilities.map((item) => (
              <Card key={item.mark} className='h-full'>
                <CardContent className='space-y-5 pt-6'>
                  <span aria-hidden className='text-primary font-mono text-sm'>
                    {item.mark}
                  </span>
                  <h3 className='font-semibold'>{item.title}</h3>
                  <p className='text-muted-foreground text-sm leading-relaxed'>
                    {item.description}
                  </p>
                </CardContent>
              </Card>
            ))}
          </div>
        </div>
      </section>
      <section
        id='solutions'
        className='home-section bg-muted/30 border-t'
        aria-labelledby='solutions-title'
      >
        <div className='home-container'>
          <p className='home-eyebrow'>SUPERMOLI / {t('Customer workflows')}</p>
          <h2 id='solutions-title' className='home-heading'>
            {t('Solutions')}
          </h2>
          <p className='home-description'>
            {t('Two onboarding paths, one place to manage API access.')}
          </p>
          <div className='mt-9 grid gap-5 md:grid-cols-2'>
            <Card className='h-full'>
              <CardContent className='space-y-5 pt-6'>
                <span className='text-primary text-sm font-medium'>
                  {t('For small businesses')}
                </span>
                <h3 className='text-2xl font-semibold'>
                  {t('Start with a reviewed invitation')}
                </h3>
                <p className='text-muted-foreground text-sm leading-relaxed'>
                  {t(
                    'Account access follows approval and a single-use invitation. Payment availability is confirmed during onboarding.'
                  )}
                </p>
                <ol className='space-y-3 border-t pt-5 text-sm'>
                  <li>01 · {t('Contact and review')}</li>
                  <li>02 · {t('Invitation and activation')}</li>
                  <li>03 · {t('Fund access and use approved models')}</li>
                </ol>
              </CardContent>
            </Card>
            <Card className='border-primary/40 h-full'>
              <CardContent className='space-y-5 pt-6'>
                <span className='text-primary text-sm font-medium'>
                  {t('For enterprises')}
                </span>
                <h3 className='text-2xl font-semibold'>
                  {t('From evaluation to a confirmed purchase')}
                </h3>
                <p className='text-muted-foreground text-sm leading-relaxed'>
                  {t(
                    'One enterprise owner account, multiple API keys. Trial terms and formal quota are confirmed separately.'
                  )}
                </p>
                <ol className='space-y-3 border-t pt-5 text-sm'>
                  <li>01 · {t('Discuss requirements and trial terms')}</li>
                  <li>02 · {t('Confirm the quote and payment')}</li>
                  <li>03 · {t('Formal access and usage review')}</li>
                </ol>
              </CardContent>
            </Card>
          </div>
        </div>
      </section>
      <section
        id='trust'
        className='home-section border-t'
        aria-labelledby='trust-title'
      >
        <div className='home-container grid items-start gap-9 lg:grid-cols-2'>
          <div>
            <p className='home-eyebrow'>SUPERMOLI / {t('Account controls')}</p>
            <h2 id='trust-title' className='home-heading'>
              {t('Access and privacy')}
            </h2>
            <p className='home-description'>
              {t(
                'Keep credentials private. Confirm data handling and service commitments before using sensitive workloads.'
              )}
            </p>
          </div>
          <div className='space-y-6 lg:pt-8'>
            <div className='border-b pb-6'>
              <h3 className='font-semibold'>{t('Access controls')}</h3>
              <p className='text-muted-foreground mt-2 text-sm leading-relaxed'>
                {t(
                  'Use separate API keys and review their scopes, limits and usage.'
                )}
              </p>
            </div>
            <div>
              <h3 className='font-semibold'>{t('Clear service boundaries')}</h3>
              <p className='text-muted-foreground mt-2 text-sm leading-relaxed'>
                {t(
                  'Model availability, pricing, support and data handling follow the terms confirmed for your account.'
                )}
              </p>
            </div>
          </div>
        </div>
      </section>
    </>
  )
}
