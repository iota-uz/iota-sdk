import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import { messageLanguage, messagePaths, registerMessages, type MessageLanguage } from './messages'

const locales = resolve(process.cwd(), '../../modules/core/presentation/locales')

describe('register messages', () => {
  it.each(['en', 'ru', 'uz', 'uz-Cyrl'] as MessageLanguage[])('match the templ texts in %s', (language) => {
    const locale = JSON.parse(readFileSync(resolve(locales, `${language}.json`), 'utf8')) as unknown
    const templ = Object.fromEntries(Object.entries(messagePaths).map(([key, path]) => [
      key, path.split('.').reduce<unknown>((node, part) => (node as Record<string, unknown>)[part], locale),
    ]))
    expect(registerMessages[language]).toEqual(templ)
  })

  it('picks the language of a tag', () => {
    expect(['ru-RU', 'uz-Cyrl-UZ', 'uz-Latn', 'de', undefined].map(messageLanguage)).toEqual(['ru', 'uz-Cyrl', 'uz', 'en', 'en'])
  })
})
