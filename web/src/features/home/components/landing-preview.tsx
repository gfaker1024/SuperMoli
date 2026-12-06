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
  BarChart3,
  Boxes,
  Film,
  Image as ImageIcon,
  KeyRound,
  LayoutGrid,
  Sparkles,
  Terminal,
} from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { Button } from '@/components/ui/button'
import { useStatus } from '@/hooks/use-status'
import { toIntlLocale } from '@/i18n/languages'
import { DEFAULT_SYSTEM_NAME } from '@/lib/constants'
import { formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

type CodeSnippetLang = 'curl' | 'python' | 'node'

const CODE_TABS: { id: CodeSnippetLang; label: string }[] = [
  { id: 'curl', label: 'cURL' },
  { id: 'python', label: 'Python' },
  { id: 'node', label: 'Node.js' },
]

function buildIllustrativeSnippet(
  lang: CodeSnippetLang,
  endpoint: string
): string {
  if (lang === 'python') {
    return `from openai import OpenAI

client = OpenAI(
    base_url="https://api.example.com/v1",
    api_key="YOUR_API_KEY",
)
# Endpoint: ${endpoint}
res = client.chat.completions.create(
    model="your-model-id",
    messages=[{"role": "user", "content": "Hello"}],
)`
  }

  if (lang === 'node') {
    return `import OpenAI from "openai";

const client = new OpenAI({
  baseURL: "https://api.example.com/v1",
  apiKey: "YOUR_API_KEY",
});
// Endpoint: ${endpoint}
const res = await client.chat.completions.create({
  model: "your-model-id",
  messages: [{ role: "user", content: "Hello" }],
});`
  }

  return `curl https://api.example.com${endpoint} \\
  -H "Authorization: Bearer YOUR_API_KEY" \\
  -H "Content-Type: application/json" \\
  -d '{"model":"your-model-id","messages":[{"role":"user","content":"Hello"}]}'`
}

type TourStep = {
  id: string
  eyebrow: string
  titleKey: string
  chip: string
  calloutTitleKey: string
  calloutTextKey: string
  endpoint: string
  usageCount: number
  sidebarIndex: number
  tabIndex: number
  modelIndex: number
}

const TOUR_STEPS: TourStep[] = [
  {
    id: 'catalog',
    eyebrow: 'MODEL GATEWAY',
    titleKey: 'Model catalog',
    chip: 'DEMO DATA',
    calloutTitleKey: 'Unified model catalog',
    calloutTextKey:
      'Browse enabled model capabilities in one workspace and filter quickly by task type.',
    endpoint: '/v1/chat/completions',
    usageCount: 124320,
    sidebarIndex: 1,
    tabIndex: 0,
    modelIndex: 0,
  },
  {
    id: 'playground',
    eyebrow: 'API PLAYGROUND',
    titleKey: 'API Playground',
    chip: 'MOCK REQUEST',
    calloutTitleKey: 'Test API calls quickly',
    calloutTextKey:
      'Use a unified request format to preview API calls, sample payloads, and status feedback.',
    endpoint: '/v1/chat/completions',
    usageCount: 126840,
    sidebarIndex: 2,
    tabIndex: 1,
    modelIndex: 1,
  },
  {
    id: 'usage',
    eyebrow: 'USAGE & COST',
    titleKey: 'Usage & billing',
    chip: 'SIMULATED',
    calloutTitleKey: 'Clear and traceable costs',
    calloutTextKey:
      'Review simulated token volume, request trends, and charged quota across models.',
    endpoint: '/v1/usage/summary',
    usageCount: 129410,
    sidebarIndex: 4,
    tabIndex: 2,
    modelIndex: 2,
  },
  {
    id: 'keys',
    eyebrow: 'ACCESS CONTROL',
    titleKey: 'API Keys',
    chip: 'DEMO SCOPE',
    calloutTitleKey: 'Scoped key management',
    calloutTextKey:
      'Issue separate API keys with quota caps, model allowlists, and expiration controls.',
    endpoint: '/v1/models',
    usageCount: 132680,
    sidebarIndex: 3,
    tabIndex: 3,
    modelIndex: 0,
  },
  {
    id: 'audit',
    eyebrow: 'SECURITY & AUDIT',
    titleKey: 'Security & audit',
    chip: 'MOCK LOGS',
    calloutTitleKey: 'Traceable key actions',
    calloutTextKey:
      'Track credential lifecycle, billing changes, and key operational events in one place.',
    endpoint: '/v1/chat/completions',
    usageCount: 135920,
    sidebarIndex: 0,
    tabIndex: 0,
    modelIndex: 1,
  },
]

const SIDEBAR_ITEMS = [
  { id: 'overview', icon: LayoutGrid, labelKey: 'Overview' },
  { id: 'catalog', icon: Boxes, labelKey: 'Model catalog' },
  { id: 'playground', icon: Terminal, labelKey: 'Playground' },
  { id: 'keys', icon: KeyRound, labelKey: 'API Keys' },
  { id: 'usage', icon: BarChart3, labelKey: 'Usage & billing' },
]

const FILTER_TABS = [
  { id: 'all', labelKey: 'All models' },
  { id: 'text', labelKey: 'Text' },
  { id: 'image', labelKey: 'Image' },
  { id: 'video', labelKey: 'Video' },
]

const DEMO_MODELS = [
  {
    id: 'text',
    icon: Sparkles,
    tone: 'home-tour-icon-warm',
    name: 'Text-Pro Demo',
    subtitleKey: 'Text · Reasoning',
  },
  {
    id: 'image',
    icon: ImageIcon,
    tone: 'home-tour-icon-blue',
    name: 'Image-Gen Demo',
    subtitleKey: 'Image generation',
  },
  {
    id: 'video',
    icon: Film,
    tone: 'home-tour-icon-violet',
    name: 'Video-Motion Demo',
    subtitleKey: 'Video generation',
  },
]

const USAGE_BAR_HEIGHTS = [
  { id: 'bar-1', heightClass: 'h-[45%]' },
  { id: 'bar-2', heightClass: 'h-[68%]' },
  { id: 'bar-3', heightClass: 'h-[40%]' },
  { id: 'bar-4', heightClass: 'h-[80%]' },
  { id: 'bar-5', heightClass: 'h-[58%]' },
  { id: 'bar-6', heightClass: 'h-[95%]' },
  { id: 'bar-7', heightClass: 'h-[72%]' },
  { id: 'bar-8', heightClass: 'h-[88%]' },
  { id: 'bar-9', heightClass: 'h-[62%]' },
]

const AUTO_ADVANCE_MS = 2800

function prefersReducedMotion(): boolean {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
    return false
  }
  return window.matchMedia('(prefers-reduced-motion: reduce)').matches
}

export function LandingPreview() {
  const { t, i18n } = useTranslation()
  const { status } = useStatus()
  const brandName = status?.system_name?.trim() || DEFAULT_SYSTEM_NAME
  const brandInitial = brandName.slice(0, 1).toUpperCase() || 'S'
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)

  const [stepIndex, setStepIndex] = useState(0)
  const [paused, setPaused] = useState(false)
  const [codeLang, setCodeLang] = useState<CodeSnippetLang>('curl')

  const activeStep = TOUR_STEPS.at(stepIndex) ?? TOUR_STEPS[0]
  const totalSteps = TOUR_STEPS.length
  const formattedStepNumber = String(stepIndex + 1).padStart(2, '0')
  const formattedTotalSteps = String(totalSteps).padStart(2, '0')
  const copyValue = buildIllustrativeSnippet(codeLang, activeStep.endpoint)

  const handleNextStep = useCallback(() => {
    setStepIndex((prev) => (prev + 1) % TOUR_STEPS.length)
  }, [])

  useEffect(() => {
    if (paused || prefersReducedMotion()) {
      return
    }
    const intervalId = window.setInterval(() => {
      setStepIndex((prev) => (prev + 1) % TOUR_STEPS.length)
    }, AUTO_ADVANCE_MS)
    return () => {
      window.clearInterval(intervalId)
    }
  }, [paused])

  let codePreviewNode = (
    <code>
      <span className='home-code-method'>POST</span> {activeStep.endpoint}
      {'\n'}
      {'Authorization: Bearer '}
      <span className='home-code-string'>YOUR_API_KEY</span>
      {'\n'}
      {'{ "model": '}
      <span className='home-code-string'>"your-model-id"</span>
      {', "scope": '}
      <span className='home-code-string'>"authorized"</span>
      {' }'}
    </code>
  )

  if (codeLang === 'python') {
    codePreviewNode = (
      <code>
        <span className='home-code-method'>client</span> = OpenAI(base_url=
        <span className='home-code-string'>"https://api.example.com/v1"</span>)
        {'\n'}
        {'res = client.chat.completions.create('}
        {'\n'}
        {'  model='}
        <span className='home-code-string'>"your-model-id"</span>
        {', api_key='}
        <span className='home-code-string'>"YOUR_API_KEY"</span>
        {')'}
      </code>
    )
  } else if (codeLang === 'node') {
    codePreviewNode = (
      <code>
        <span className='home-code-method'>const</span> client = new OpenAI(
        {'{ baseURL: '}
        <span className='home-code-string'>"https://api.example.com/v1"</span>
        {' }'})
        {'\n'}
        {'await client.chat.completions.create({'}
        {'\n'}
        {'  model: '}
        <span className='home-code-string'>"your-model-id"</span>
        {', apiKey: '}
        <span className='home-code-string'>"YOUR_API_KEY"</span>
        {' })'}
      </code>
    )
  }

  return (
    <figure
      className='home-tour relative min-w-0'
      aria-label={t('Product preview')}
      onMouseEnter={() => setPaused(true)}
      onMouseLeave={() => setPaused(false)}
      onFocusCapture={() => setPaused(true)}
      onBlurCapture={(event) => {
        const nextTarget = event.relatedTarget
        if (
          !(nextTarget instanceof Node) ||
          !event.currentTarget.contains(nextTarget)
        ) {
          setPaused(false)
        }
      }}
    >
      <div className='home-tour-stage relative'>
        <div
          aria-hidden='true'
          className='home-tour-stack home-tour-stack-back'
        />
        <div
          aria-hidden='true'
          className='home-tour-stack home-tour-stack-mid'
        />
        <div className='home-tour-screen relative z-10 overflow-hidden'>
          {/* Mini Workspace Appbar */}
          <div className='home-tour-appbar flex items-center justify-between gap-3 px-3.5 py-2'>
            <div className='flex min-w-0 items-center gap-2'>
              <span
                aria-hidden='true'
                className='home-tour-brand-badge inline-grid size-5 shrink-0 place-items-center rounded text-[11px] font-bold text-white'
              >
                {brandInitial}
              </span>
              <span className='truncate text-xs font-semibold'>{brandName}</span>
            </div>
            <div
              aria-hidden='true'
              className='hidden items-center gap-3.5 text-[11px] sm:flex'
            >
              <span className='text-primary font-medium'>
                {t('Model catalog')}
              </span>
              <span className='text-muted-foreground'>{t('Playground')}</span>
              <span className='text-muted-foreground'>
                {t('Usage & billing')}
              </span>
            </div>
            <span className='home-tour-search-chip hidden shrink-0 rounded px-2 py-0.5 text-[10px] md:inline-flex'>
              {t('Product preview')}
            </span>
          </div>

          {/* Workspace Body */}
          <div className='home-tour-body grid sm:grid-cols-[118px_minmax(0,1fr)]'>
            <aside
              aria-hidden='true'
              className='home-tour-sidebar hidden flex-col gap-1 p-2.5 sm:flex'
            >
              <span className='text-muted-foreground px-1.5 pb-1 text-[9px] font-semibold tracking-widest uppercase'>
                WORKSPACE
              </span>
              {SIDEBAR_ITEMS.map((item, idx) => {
                const Icon = item.icon
                return (
                  <div
                    key={item.id}
                    className={cn(
                      'home-tour-side-item flex items-center gap-1.5 rounded-md px-2 py-1.5 text-[11px] transition-colors',
                      idx === activeStep.sidebarIndex && 'is-active'
                    )}
                  >
                    <Icon className='size-3.5 shrink-0' />
                    <span className='truncate'>{t(item.labelKey)}</span>
                  </div>
                )
              })}
            </aside>

            <div className='home-tour-main min-w-0 p-3 sm:p-3.5'>
              <div className='flex items-start justify-between gap-2'>
                <div className='min-w-0'>
                  <p className='text-muted-foreground text-[9px] font-semibold tracking-[0.14em] uppercase'>
                    {activeStep.eyebrow}
                  </p>
                  <h2 className='mt-0.5 truncate text-sm font-semibold sm:text-base'>
                    {t(activeStep.titleKey)}
                  </h2>
                </div>
                <span className='home-tour-chip shrink-0 rounded-full px-2 py-0.5 text-[9px] font-medium tracking-wider uppercase'>
                  {activeStep.chip}
                </span>
              </div>

              {/* Filter Tabs */}
              <div
                aria-hidden='true'
                className='home-tour-tabs mt-2 flex items-center gap-4 border-b pb-1.5 text-[11px]'
              >
                {FILTER_TABS.map((tab, idx) => (
                  <span
                    key={tab.id}
                    className={cn(
                      'relative -mb-1.5 pb-1.5 transition-colors',
                      idx === activeStep.tabIndex
                        ? 'text-primary border-primary border-b-2 font-medium'
                        : 'text-muted-foreground'
                    )}
                  >
                    {t(tab.labelKey)}
                  </span>
                ))}
              </div>

              {/* 3 Model Cards */}
              <div className='mt-2.5 grid grid-cols-3 gap-2'>
                {DEMO_MODELS.map((model, idx) => {
                  const Icon = model.icon
                  return (
                    <div
                      key={model.id}
                      className={cn(
                        'home-tour-model-card flex min-w-0 items-center gap-2 rounded-lg border p-2 transition-all duration-300',
                        idx === activeStep.modelIndex && 'is-selected'
                      )}
                    >
                      <span
                        aria-hidden='true'
                        className={cn(
                          'grid size-6 shrink-0 place-items-center rounded-md',
                          model.tone
                        )}
                      >
                        <Icon className='size-3.5' />
                      </span>
                      <div className='min-w-0'>
                        <p className='truncate text-[10px] font-semibold'>
                          {model.name}
                        </p>
                        <p className='text-muted-foreground truncate text-[9px]'>
                          {t(model.subtitleKey)}
                        </p>
                      </div>
                    </div>
                  )
                })}
              </div>

              {/* Lower Code + Mini Usage Row */}
              <div className='mt-2.5 grid gap-2.5 md:grid-cols-[1.38fr_0.62fr]'>
                <div className='home-tour-code flex min-w-0 flex-col overflow-hidden rounded-lg border'>
                  <div className='flex items-center justify-between gap-2 border-b px-2 py-1'>
                    <div
                      className='flex items-center gap-1'
                      role='tablist'
                      aria-label={t('Request example')}
                    >
                      {CODE_TABS.map((tab) => (
                        <button
                          key={tab.id}
                          type='button'
                          role='tab'
                          aria-selected={codeLang === tab.id}
                          onClick={() => setCodeLang(tab.id)}
                          className={cn(
                            'home-tour-lang-tab rounded px-1.5 py-0.5 text-[10px] font-medium transition-colors',
                            codeLang === tab.id && 'is-active'
                          )}
                        >
                          {tab.label}
                        </button>
                      ))}
                    </div>
                    <CopyButton
                      value={copyValue}
                      size='icon'
                      className='size-6'
                      iconClassName='size-3'
                      aria-label={t('Copy request example')}
                    />
                  </div>
                  <pre
                    className='flex-1 overflow-x-auto p-2.5 font-mono text-[10px] leading-relaxed'
                    tabIndex={0}
                    aria-label={t('Request example')}
                  >
                    {codePreviewNode}
                  </pre>
                </div>

                <div className='home-tour-usage flex min-w-0 flex-col justify-between rounded-lg border p-2.5'>
                  <div>
                    <p className='text-muted-foreground text-[9px] font-medium tracking-wider uppercase'>
                      {t('Monthly usage')}
                    </p>
                    <p className='mt-0.5 text-base font-bold tracking-tight tabular-nums sm:text-lg'>
                      {formatNumber(activeStep.usageCount, locale)}
                    </p>
                  </div>
                  <div
                    aria-hidden='true'
                    className='home-tour-bars my-1.5 flex h-8 items-end gap-1'
                  >
                    {USAGE_BAR_HEIGHTS.map((bar) => (
                      <i
                        key={bar.id}
                        className={cn(
                          'flex-1 rounded-t-xs',
                          bar.heightClass
                        )}
                      />
                    ))}
                  </div>
                  <p className='text-muted-foreground text-[9px]'>
                    {t('Tokens · simulated')}
                  </p>
                </div>
              </div>
            </div>
          </div>

          {/* Compact Integrated Product Tour Dock */}
          <div className='home-tour-dock relative' aria-label={t('Product tour')}>
            <div aria-hidden='true' className='home-tour-progress'>
              <span
                key={activeStep.id}
                className={cn(
                  'home-tour-progress-fill',
                  paused && 'is-paused'
                )}
              />
            </div>
            <div className='flex flex-col gap-2.5 px-3.5 py-3 sm:flex-row sm:items-center sm:justify-between sm:gap-4'>
              <div className='min-w-0'>
                <div className='flex flex-wrap items-center gap-2'>
                  <span className='home-tour-step-badge text-[10px] font-semibold tracking-[0.12em] uppercase'>
                    PRODUCT TOUR · {formattedStepNumber} / {formattedTotalSteps}
                  </span>
                  <h3 className='text-xs font-semibold sm:text-sm'>
                    {t(activeStep.calloutTitleKey)}
                  </h3>
                </div>
                <p className='text-muted-foreground mt-0.5 text-xs leading-relaxed'>
                  {t(activeStep.calloutTextKey)}
                </p>
              </div>
              <div className='flex shrink-0 items-center justify-between gap-3 sm:justify-end'>
                <span className='text-muted-foreground text-[11px] tabular-nums'>
                  {stepIndex + 1} / {totalSteps}
                </span>
                <div
                  className='flex items-center gap-1.5'
                  role='group'
                  aria-label={t('Tour steps')}
                >
                  {TOUR_STEPS.map((step, idx) => (
                    <button
                      key={step.id}
                      type='button'
                      onClick={() => setStepIndex(idx)}
                      aria-label={t('Go to step {{step}}', { step: idx + 1 })}
                      aria-current={idx === stepIndex ? 'step' : undefined}
                      className={cn(
                        'home-tour-dot size-2 rounded-full transition-all',
                        idx === stepIndex && 'is-on'
                      )}
                    />
                  ))}
                </div>
                <Button
                  type='button'
                  size='xs'
                  className='home-btn-gradient rounded-md px-3 text-xs'
                  onClick={handleNextStep}
                >
                  {t('Next')} <span aria-hidden='true'>→</span>
                </Button>
              </div>
            </div>
          </div>
        </div>
      </div>

      <figcaption className='text-muted-foreground mt-3 flex flex-wrap items-center justify-between gap-2 px-1 text-xs'>
        <span className='inline-flex items-center gap-2 font-medium tracking-wider uppercase'>
          <span
            aria-hidden='true'
            className={cn('home-tour-live-dot', paused && 'is-paused')}
          />
          PRODUCT TOUR
          {paused && (
            <span className='home-tour-paused-pill rounded-full px-2 py-0.5 text-[10px] font-medium tracking-normal normal-case'>
              {t('Paused')}
            </span>
          )}
        </span>
        <span>{t('Illustration only. No requests are sent.')}</span>
      </figcaption>
    </figure>
  )
}
