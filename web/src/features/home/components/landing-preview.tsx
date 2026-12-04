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

import { CopyButton } from '@/components/copy-button'
import { Card, CardContent } from '@/components/ui/card'
import { useStatus } from '@/hooks/use-status'
import { DEFAULT_SYSTEM_NAME } from '@/lib/constants'

const REQUEST_EXAMPLE = `POST /v1/chat/completions
Authorization: Bearer YOUR_API_KEY
Content-Type: application/json

{
  "model": "your-model-id",
  "messages": [{ "role": "user", "content": "Hello" }]
}`

export function LandingPreview() {
  const { t } = useTranslation()
  const { status } = useStatus()
  const brandName = status?.system_name?.trim() || DEFAULT_SYSTEM_NAME
  return (
    <figure className='home-preview relative min-w-0'>
      <Card className='relative overflow-hidden shadow-xl'>
        <div className='bg-muted/50 flex items-center justify-between gap-3 border-b px-5 py-4'>
          <span className='text-sm font-semibold'>{brandName}</span>
          <span className='text-primary text-xs font-medium'>
            {t('Product preview')}
          </span>
        </div>
        <CardContent className='space-y-6 pt-6'>
          <div>
            <h2 className='text-lg font-semibold'>
              {t('One workspace for model access')}
            </h2>
            <p className='text-muted-foreground mt-1 text-xs leading-relaxed'>
              {t(
                'Models are enabled per account. Confirm availability, price and protocol before use.'
              )}
            </p>
          </div>
          <div className='grid grid-cols-3 gap-2'>
            {[t('Models'), t('API Keys'), t('Usage Logs')].map(
              (label, index) => (
                <div key={label} className='bg-muted/40 rounded-xl border p-3'>
                  <span aria-hidden className='text-primary mb-3 block text-lg'>
                    {['◇', '⌘', '≡'][index]}
                  </span>
                  <span className='block text-xs font-medium [overflow-wrap:anywhere]'>
                    {label}
                  </span>
                </div>
              )
            )}
          </div>
          <div className='bg-background min-w-0 overflow-hidden rounded-xl border'>
            <div className='flex items-center justify-between gap-2 border-b px-4 py-2'>
              <span className='text-muted-foreground text-xs'>
                {t('Request example')}
              </span>
              <CopyButton
                value={REQUEST_EXAMPLE}
                aria-label={t('Copy request example')}
              />
            </div>
            <pre
              className='overflow-x-auto p-4 text-xs leading-6'
              tabIndex={0}
              aria-label={t('Request example')}
            >
              <code>{REQUEST_EXAMPLE}</code>
            </pre>
          </div>
          <p className='text-muted-foreground text-xs leading-relaxed'>
            {t('Replace the model ID and API key before use.')}
          </p>
        </CardContent>
      </Card>
      <figcaption className='text-muted-foreground mt-5 text-center text-xs'>
        {t('Illustration only. No requests are sent.')}
      </figcaption>
    </figure>
  )
}
