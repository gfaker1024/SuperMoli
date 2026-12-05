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
import { act, fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createInstance } from 'i18next'
import { useState } from 'react'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { beforeEach, expect, it, vi } from 'vitest'

import { BillingHistoryDialog } from '@/features/wallet/components/dialogs/billing-history-dialog'
import en from '@/i18n/locales/en.json'
import zh from '@/i18n/locales/zh.json'
import { api } from '@/lib/api'

import { RechargeFormCard } from '../components/recharge-form-card'

const i18n = createInstance()

it.each([false, true])(
  'keeps history and exposes authorized enterprise Stripe checkout (%s)',
  async (stripeEnabled) => {
    await i18n.changeLanguage('zh')
    const openHistory = vi.fn()
    render(
      <I18nextProvider i18n={i18n}>
        <RechargeFormCard
          stripeCNY
          topupInfo={{
            enterprise_topup_restricted: true,
            enable_online_topup: false,
            enable_stripe_topup: stripeEnabled,
            enable_redemption: false,
            pay_methods: stripeEnabled
              ? [{ name: 'Stripe', type: 'stripe' }]
              : [],
            min_topup: 10,
            stripe_min_topup: 10,
            amount_options: [],
            discount: {},
          }}
          presetAmounts={[{ value: 10 }]}
          selectedPreset={null}
          onSelectPreset={vi.fn()}
          topupAmount={10}
          onTopupAmountChange={vi.fn()}
          paymentAmount={10}
          calculating={false}
          onPaymentMethodSelect={vi.fn()}
          paymentLoading={null}
          redemptionCode=''
          onRedemptionCodeChange={vi.fn()}
          onRedeem={vi.fn()}
          redeeming={false}
          onOpenBilling={openHistory}
        />
      </I18nextProvider>
    )
    if (stripeEnabled) {
      expect(screen.getByRole('button', { name: 'Stripe' })).toBeVisible()
      expect(screen.getByRole('textbox', { name: '自定义金额' })).toBeVisible()
    } else {
      expect(screen.getByText('企业试用账号无法自助付款。')).toBeVisible()
      expect(
        screen.queryByRole('button', { name: 'Stripe' })
      ).not.toBeInTheDocument()
      expect(
        screen.queryByRole('textbox', { name: '自定义金额' })
      ).not.toBeInTheDocument()
    }
    expect(
      screen.queryByRole('button', { name: '兑换额度' })
    ).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: '订单历史' }))
    expect(openHistory).toHaveBeenCalledOnce()
  }
)

it('keeps an editable CNY draft and hides unavailable payment methods', async () => {
  await i18n.changeLanguage('en')
  const pay = vi.fn()
  function WalletInput() {
    const [amount, setAmount] = useState(20)
    return (
      <RechargeFormCard
        stripeCNY
        topupInfo={{
          enable_online_topup: false,
          enable_stripe_topup: false,
          stripe_cny_topup_enabled: true,
          stripe_exchange_rate: '6.7',
          stripe_credit_multiplier: 2,
          pay_methods: [{ name: 'Stripe', type: 'stripe' }],
          min_topup: 10,
          stripe_min_topup: 10,
          amount_options: [],
          discount: {},
        }}
        presetAmounts={[{ value: 20.1 }]}
        selectedPreset={null}
        onSelectPreset={() => setAmount(20.1)}
        topupAmount={amount}
        onTopupAmountChange={setAmount}
        paymentAmount={amount}
        calculating={false}
        onPaymentMethodSelect={pay}
        paymentLoading={null}
        redemptionCode=''
        onRedemptionCodeChange={vi.fn()}
        onRedeem={vi.fn()}
        redeeming={false}
      />
    )
  }
  render(
    <I18nextProvider i18n={i18n}>
      <WalletInput />
    </I18nextProvider>
  )
  expect
    .soft(screen.queryByRole('button', { name: 'Stripe' }))
    .not.toBeInTheDocument()
  expect
    .soft(screen.getByRole('button', { name: /20\.10/ }))
    .toHaveTextContent(/6[.,]00/)
  const input = screen.getByLabelText('Custom Amount')
  await userEvent.clear(input)
  await userEvent.type(input, '1')
  expect.soft((input as HTMLInputElement).value).toBe('1')
  await userEvent.type(input, '5.01')
  expect(input).toHaveValue('15.01')
  fireEvent.change(input, { target: { value: '10.000' } })
  expect(input).toHaveValue('10.000')
  expect(pay).not.toHaveBeenCalled()
})

it('shows frozen Stripe USD credit separately from CNY cash in billing history', async () => {
  await i18n.changeLanguage('en')
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        total: 1,
        items: [
          {
            id: 1,
            user_id: 2,
            amount: 1000,
            money: 1.492538,
            payment_amount: 1000,
            payment_currency: 'cny',
            payment_environment: 'test',
            payment_method: 'stripe',
            trade_no: 'cny-frozen-credit',
            create_time: 1,
            status: 'success',
          },
        ],
      },
    },
  })
  render(
    <I18nextProvider i18n={i18n}>
      <BillingHistoryDialog open onOpenChange={vi.fn()} />
    </I18nextProvider>
  )
  await screen.findByText('cny-frozen-credit')
  expect(screen.getByText('$1.49')).toBeVisible()
  expect(screen.queryByText('$1,000.00')).not.toBeInTheDocument()
  expect(screen.getByText(/CNY/)).toHaveTextContent('10.00')
})

it('previews CNY presets and USD credit with payments unavailable and preserves custom cents', async () => {
  await i18n.changeLanguage('en')
  const changeAmount = vi.fn()
  const pay = vi.fn()
  render(
    <I18nextProvider i18n={i18n}>
      <RechargeFormCard
        topupInfo={{
          enable_online_topup: false,
          enable_stripe_topup: false,
          stripe_cny_topup_enabled: true,
          stripe_exchange_rate: '6.7',
          pay_methods: [],
          min_topup: 1,
          stripe_min_topup: 10,
          amount_options: [],
          discount: {},
        }}
        stripeCNY
        presetAmounts={[10, 20, 50, 100, 200, 500, 1000, 2000].map((value) => ({
          value,
        }))}
        selectedPreset={null}
        topupAmount={20}
        paymentAmount={20}
        calculating={false}
        paymentLoading={null}
        redemptionCode=''
        redeeming={false}
        onSelectPreset={vi.fn()}
        onTopupAmountChange={changeAmount}
        onPaymentMethodSelect={pay}
        onRedemptionCodeChange={vi.fn()}
        onRedeem={vi.fn()}
      />
    </I18nextProvider>
  )
  expect(screen.getByRole('button', { name: /10\.00/ })).toHaveTextContent(
    '1.49'
  )
  expect(screen.getByText(/1 USD = 6.7 CNY/)).toBeVisible()
  const input = screen.getByLabelText('Custom Amount')
  expect(input).toHaveAttribute('step', '0.01')
  expect(input).toHaveAttribute('max', '2000')
  fireEvent.change(input, { target: { value: '10.01' } })
  expect(changeAmount).toHaveBeenLastCalledWith(10.01)
  fireEvent.change(input, { target: { value: '10.001' } })
  expect(changeAmount).toHaveBeenLastCalledWith(0)
  expect(pay).not.toHaveBeenCalled()
  expect(
    screen.queryByRole('button', { name: 'Stripe' })
  ).not.toBeInTheDocument()
})

beforeEach(async () => {
  await i18n.use(initReactI18next).init({
    lng: 'zh',
    fallbackLng: false,
    nsSeparator: false,
    resources: { en, zh },
    interpolation: { escapeValue: false },
  })
})

it('shows the Stripe receipt payment rather than credited USD and keeps it when the language changes', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        total: 1,
        items: [
          {
            id: 1,
            user_id: 2,
            amount: 1,
            money: 1,
            payment_amount: 1000,
            payment_currency: 'cny',
            payment_method: 'stripe',
            trade_no: 'cny-receipt',
            create_time: 1,
            status: 'success',
          },
        ],
      },
    },
  })
  render(
    <I18nextProvider i18n={i18n}>
      <BillingHistoryDialog open onOpenChange={vi.fn()} />
    </I18nextProvider>
  )
  await screen.findByText('cny-receipt')
  for (const language of [
    'zhCN',
    'zhTW',
    'en',
    'fr',
    'ja',
    'ru',
    'vi',
    'invalid',
  ]) {
    await act(() => i18n.changeLanguage(language))
    expect(screen.getByText(/CNY/)).toHaveTextContent(/10[.,]00/)
  }
})

it('translates billing history statuses and updates them when the language changes', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        total: 3,
        items: ['success', 'pending', 'expired'].map((status, id) => ({
          id,
          status,
          amount: 10,
          money: 10,
          trade_no: `order-${id}`,
          payment_method: 'stripe',
          create_time: 1,
        })),
      },
    },
  })
  render(
    <I18nextProvider i18n={i18n}>
      <BillingHistoryDialog open onOpenChange={vi.fn()} />
    </I18nextProvider>
  )
  await screen.findByText('order-0')
  for (const label of ['成功', '待确认', '已过期']) {
    expect(screen.getByText(label)).toBeVisible()
  }
  await act(() => i18n.changeLanguage('en'))
  for (const label of ['Success', 'Pending', 'Expired']) {
    expect(screen.getByText(label)).toBeVisible()
  }
})

it.each([
  { priceRatio: 7.3, paid: '584', saved: '146', full: '146' },
  { priceRatio: 0.000123, paid: '0.0098', saved: '0.0025', full: '0.0025' },
])(
  'translates recharge presets and minimum amount without changing precision at price ratio $priceRatio',
  async ({ priceRatio, paid, saved, full }) => {
    render(
      <I18nextProvider i18n={i18n}>
        <RechargeFormCard
          topupInfo={{
            enable_online_topup: true,
            enable_stripe_topup: false,
            pay_methods: [],
            min_topup: 1,
            stripe_min_topup: 1,
            amount_options: [100, 20],
            discount: {},
          }}
          presetAmounts={[{ value: 100, discount: 0.8 }, { value: 20 }]}
          selectedPreset={null}
          topupAmount={1}
          paymentAmount={priceRatio}
          priceRatio={priceRatio}
          calculating={false}
          paymentLoading={null}
          redemptionCode=''
          redeeming={false}
          onSelectPreset={vi.fn()}
          onTopupAmountChange={vi.fn()}
          onPaymentMethodSelect={vi.fn()}
          onRedemptionCodeChange={vi.fn()}
          onRedeem={vi.fn()}
        />
      </I18nextProvider>
    )
    expect(screen.getByRole('button', { name: /^100 / })).toHaveTextContent(
      `优惠 20%支付 ${paid} • 节省 ${saved}`
    )
    expect(screen.getByRole('button', { name: /^20 / })).toHaveTextContent(
      `支付 ${full}`
    )
    expect(screen.getByPlaceholderText('最低 1')).toBeVisible()
    await act(() => i18n.changeLanguage('en'))
    expect(screen.getByRole('button', { name: /^100 / })).toHaveTextContent(
      `20% OFFPay ${paid} • Save ${saved}`
    )
    expect(screen.getByRole('button', { name: /^20 / })).toHaveTextContent(
      `Pay ${full}`
    )
    expect(screen.getByPlaceholderText('Minimum 1')).toBeVisible()
  }
)
