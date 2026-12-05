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
import { spawnSync } from 'node:child_process'
import {
  mkdtempSync,
  mkdirSync,
  readFileSync,
  realpathSync,
  rmSync,
  writeFileSync,
} from 'node:fs'
import { tmpdir } from 'node:os'
import path from 'node:path'

import { expect, test } from 'vitest'

const script =
  process.env.COPYRIGHT_TEST_SCRIPT ?? path.resolve('scripts/add-copyright.mjs')
const existing = readFileSync(
  path.resolve('scripts/add-copyright.mjs'),
  'utf8'
).match(/^\/\*[\s\S]*?\*\//)?.[0]
if (!existing) throw new Error('Existing project notice required')

// Only disposable fixtures are written; all repository headers stay untouched.
test('existing notices retain historical dates, whitespace, BOM and shebang byte for byte', () => {
  const root = mkdtempSync(path.join(tmpdir(), 'supermoli-copyright-'))
  try {
    mkdirSync(path.join(root, 'src'))
    const notice = existing.replace('2023-2026', '2020')
    const fixtures = [
      `${notice}\n\nexport const value = 1\n`,
      `\uFEFF${notice}\nexport const value = 2\n`,
      `#!/usr/bin/env node\n${notice}\nexport const value = 3\n`,
      `${notice.replaceAll(/\r?\n/g, '\r\n')}\r\nexport const value = 4\r\n`,
    ]
    fixtures.forEach((text, index) =>
      writeFileSync(path.join(root, 'src', `fixture-${index}.ts`), text)
    )
    expect(
      spawnSync(process.execPath, [script, '--check'], { cwd: root }).status
    ).toBe(0)
    expect(spawnSync(process.execPath, [script], { cwd: root }).status).toBe(0)
    fixtures.forEach((text, index) =>
      expect(
        readFileSync(path.join(root, 'src', `fixture-${index}.ts`), 'utf8')
      ).toBe(text)
    )
  } finally {
    const actual = realpathSync(root)
    expect(path.dirname(actual)).toBe(realpathSync(tmpdir()))
    expect(path.basename(actual)).toMatch(/^supermoli-copyright-/)
    rmSync(actual, { recursive: true, force: true })
  }
})

test('missing notice fails check, is added once, and third-party attribution stays intact', () => {
  const root = mkdtempSync(path.join(tmpdir(), 'supermoli-copyright-'))
  try {
    mkdirSync(path.join(root, 'src'))
    writeFileSync(path.join(root, 'src/missing.ts'), 'export const value = 1\n')
    const thirdParty =
      '/* Copyright 2020 Example upstream */\nexport const value = 2\n'
    writeFileSync(path.join(root, 'src/third-party.ts'), thirdParty)
    expect(
      spawnSync(process.execPath, [script, '--check'], { cwd: root }).status
    ).toBe(1)
    expect(spawnSync(process.execPath, [script], { cwd: root }).status).toBe(0)
    const once = readFileSync(path.join(root, 'src/missing.ts'), 'utf8')
    expect(once).toContain('QuantumNous')
    expect(spawnSync(process.execPath, [script], { cwd: root }).status).toBe(0)
    expect(readFileSync(path.join(root, 'src/missing.ts'), 'utf8')).toBe(once)
    expect(readFileSync(path.join(root, 'src/third-party.ts'), 'utf8')).toBe(
      thirdParty
    )
    expect(
      spawnSync(process.execPath, [script, '--check'], { cwd: root }).status
    ).toBe(0)
  } finally {
    const actual = realpathSync(root)
    expect(path.dirname(actual)).toBe(realpathSync(tmpdir()))
    expect(path.basename(actual)).toMatch(/^supermoli-copyright-/)
    rmSync(actual, { recursive: true, force: true })
  }
})

test('formatter writes source formatting while retaining a CRLF project notice exactly', () => {
  const root = mkdtempSync(path.join(tmpdir(), 'supermoli-copyright-'))
  try {
    const notice = existing
      .replace('2023-2026', '2020')
      .replaceAll(/\r?\n/g, '\r\n')
    writeFileSync(path.join(root, '.gitignore'), '')
    writeFileSync(
      path.join(root, '.oxfmtrc.json'),
      '{"endOfLine":"lf","semi":false,"singleQuote":true}'
    )
    writeFileSync(
      path.join(root, 'fixture.ts'),
      `${notice}\r\nexport const value=1\r\n`
    )
    const formatter =
      process.env.FORMAT_TEST_SCRIPT ??
      path.resolve('scripts/format-with-protected-headers.mjs')
    const result = spawnSync(process.execPath, [formatter, '--write'], {
      cwd: root,
    })
    expect(result.status).toBe(0)
    expect(
      readFileSync(path.join(root, 'fixture.ts'), 'utf8').startsWith(notice)
    ).toBe(true)
  } finally {
    const actual = realpathSync(root)
    expect(path.dirname(actual)).toBe(realpathSync(tmpdir()))
    expect(path.basename(actual)).toMatch(/^supermoli-copyright-/)
    rmSync(actual, { recursive: true, force: true })
  }
})
