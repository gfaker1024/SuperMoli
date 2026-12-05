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
import { z } from 'zod'

import { accountPasswordSchema } from '@/lib/password-policy'

export const emailSchema = z
  .string()
  .trim()
  .max(50, 'Invalid parameters')
  .email('Please enter a valid email address')
export const invitationSchema = z.object({
  email: emailSchema,
  source_id: z
    .string()
    .regex(/^[a-z0-9][a-z0-9_-]{0,63}$/, 'Invalid parameters'),
  customer_kind: z.enum(['small_b', 'enterprise']),
  approval_ref: z
    .string()
    .regex(/^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$/, 'Invalid parameters'),
})
export const activationSchema = (proof: boolean, referral = false) =>
  z
    .object({
      email: emailSchema,
      code: proof
        ? z.string()
        : z.string().superRefine((value, context) => {
            if (/^smi_[A-Za-z0-9_-]{43}$/.test(value)) return
            if (referral && /^[A-Za-z0-9]{12}$/.test(value)) return
            context.addIssue({
              code: 'custom',
              message:
                referral && !value.startsWith('smi_')
                  ? 'Referral code is invalid or disabled. Check the code and try again.'
                  : 'Invalid parameters',
            })
          }),
      username: proof
        ? z
            .string()
            .trim()
            .refine(
              (v) =>
                [...v].length > 0 && [...v].length <= 20 && !/\p{Cc}/u.test(v),
              'Invalid parameters'
            )
        : z.string(),
      password: proof ? accountPasswordSchema : z.string(),
      confirmPassword: proof
        ? z.string().min(1, 'Please confirm your password')
        : z.string(),
    })
    .refine((v) => !proof || v.password === v.confirmPassword, {
      message: "Passwords don't match.",
      path: ['confirmPassword'],
    })

export type ActivationValues = z.infer<ReturnType<typeof activationSchema>>
export type InvitationValues = z.infer<typeof invitationSchema>
