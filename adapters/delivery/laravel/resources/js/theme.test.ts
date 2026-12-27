import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type ThemeSwitch from './components/ThemeSwitch.vue'

enableAutoUnmount(afterEach)

const system = '(prefers-color-scheme: dark)'
let dark: CSSMediaRule

beforeEach(() => {
    // A fresh theme.ts for each case: it holds the choice and the rules it found.
    vi.resetModules()
    localStorage.clear()
    document.documentElement.style.colorScheme = ''
    const style = document.createElement('style')
    style.textContent = '@media (prefers-color-scheme: dark) { :root { --bg: black } } @media (max-width: 10px) { :root { --bg: gray } }'
    document.head.replaceChildren(style)
    dark = style.sheet!.cssRules[0] as CSSMediaRule
})
afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
})
/** A storage that refuses: a spy on the real one is not undone. */
const refuse = () => {
    throw new Error('refused')
}

const load = () => import('./theme')
/** What the page is told: the question of tokens.css and the browser's own parts. */
const drawn = () => [dark.media.mediaText, document.documentElement.style.colorScheme]
const other = () => (document.styleSheets[0].cssRules[1] as CSSMediaRule).media.mediaText
const elsewhere = (key: string, newValue: string | null) => window.dispatchEvent(Object.assign(new Event('storage'), { key, newValue }))

describe('setTheme', () => {
    it.each([
        ['dark', 'all'],
        ['light', 'not all'],
    ] as const)('draws %s whatever the system has, and keeps it in this browser', async (to, media) => {
        const { setTheme, theme } = await load()
        const before = other()
        setTheme(to)
        expect(theme.value).toBe(to)
        expect(drawn()).toEqual([media, to])
        expect(localStorage.getItem('reel.theme')).toBe(to)
        expect(other()).toBe(before)
    })

    it('undoes a choice for the system', async () => {
        const { setTheme, theme } = await load()
        setTheme('dark')
        setTheme('light')
        setTheme('system')
        expect(theme.value).toBe('system')
        expect(drawn()).toEqual([system, ''])
        expect(localStorage.getItem('reel.theme')).toBe('system')
    })

    it('holds the choice where nothing can be kept', async () => {
        const { setTheme, theme } = await load()
        const setItem = vi.fn(refuse)
        vi.stubGlobal('localStorage', { setItem })
        setTheme('dark')
        expect(setItem).toHaveBeenCalledWith('reel.theme', 'dark')
        expect(theme.value).toBe('dark')
        expect(drawn()).toEqual(['all', 'dark'])
    })
})

describe('startTheme', () => {
    it.each([
        ['dark', 'dark', 'all', 'dark'],
        ['light', 'light', 'not all', 'light'],
        ['system', 'system', system, ''],
        ['purple', 'system', system, ''],
        [null, 'system', system, ''],
    ])('restores what was kept: %s', async (kept, to, media, scheme) => {
        if (kept !== null) localStorage.setItem('reel.theme', kept)
        const { startTheme, theme } = await load()
        startTheme()
        expect(theme.value).toBe(to)
        expect(drawn()).toEqual([media, scheme])
    })

    it('stays as the system where the kept choice cannot be read', async () => {
        // Kept, so that a storage that answered would show.
        localStorage.setItem('reel.theme', 'dark')
        const getItem = vi.fn(refuse)
        vi.stubGlobal('localStorage', { getItem })
        const { startTheme, theme } = await load()
        startTheme()
        expect(getItem).toHaveBeenCalledWith('reel.theme')
        expect(theme.value).toBe('system')
        expect(drawn()).toEqual([system, ''])
    })

    it('follows a choice made in another tab, and no other key', async () => {
        const listened = vi.spyOn(window, 'addEventListener')
        const { startTheme, theme } = await load()
        startTheme()
        elsewhere('reel.other', 'dark')
        expect(theme.value).toBe('system')
        elsewhere('reel.theme', 'dark')
        expect(theme.value).toBe('dark')
        expect(drawn()).toEqual(['all', 'dark'])
        elsewhere('reel.theme', null)
        expect(theme.value).toBe('system')
        expect(drawn()).toEqual([system, ''])
        for (const [type, listener] of listened.mock.calls) window.removeEventListener(type, listener)
    })
})

describe('the theme switch', () => {
    it('shows the choice and sets the one pressed', async () => {
        // Loaded with the fresh theme.ts that this case reads.
        const { default: Switch } = (await import('./components/ThemeSwitch.vue')) as { default: typeof ThemeSwitch }
        const { theme } = await load()
        const page = mount(Switch)
        expect(page.find('button').attributes('aria-label')).toBe('Theme')
        expect(page.find('button .sr').text()).toBe('As the system')
        await page.find('button').trigger('click')
        expect(page.findAll('[role="option"]').map((o) => o.text())).toEqual(['As the system', 'Light', 'Dark'])
        await page.findAll('[role="option"]')[2].trigger('click')
        expect(theme.value).toBe('dark')
        expect(localStorage.getItem('reel.theme')).toBe('dark')
        expect(drawn()).toEqual(['all', 'dark'])
        expect(page.find('button .sr').text()).toBe('Dark')
    })
})
