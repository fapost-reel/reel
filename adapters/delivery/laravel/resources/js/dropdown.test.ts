import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Choice } from './choice'
import Dropdown from './components/Dropdown.vue'

enableAutoUnmount(afterEach)
beforeEach(() => (document.body.innerHTML = ''))
afterEach(() => vi.useRealTimers())

const options: Choice[] = [
    { value: 'a', name: 'alpha', title: 'The first gate' },
    { value: 'b', name: 'beta', note: 'the second one' },
    { value: 'g', name: 'gate', icon: 'sun' },
]

/** The model is held by the test, as a page holds it. */
function show(props: Record<string, unknown> = {}) {
    const page = mount(Dropdown, {
        attachTo: document.body,
        props: {
            options, modelValue: 'b', label: 'Letter',
            'onUpdate:modelValue': (value: string) => page.setProps({ modelValue: value }),
            ...props,
        },
    })
    return page
}
type Page = ReturnType<typeof show>

const opener = (page: Page) => page.find<HTMLButtonElement>('button')
const rows = (page: Page) => page.findAll('[role="option"]')
const names = (page: Page) => rows(page).map((o) => o.find('span').element.firstChild!.textContent!.trim())
const isOpen = (page: Page) => page.find('[role="listbox"]').exists()
/** The row the arrows stand on, as a screen reader is told of it. */
const active = (page: Page) => {
    const holder = page.find('input').exists() ? page.find('input') : opener(page)
    const id = holder.attributes('aria-activedescendant')
    return rows(page).find((o) => o.attributes('id') === id)?.find('span').element.firstChild!.textContent!.trim()
}
async function press(page: Page, key: string, on = 'button') {
    await page.find(on).trigger('keydown', { key })
    await flushPromises()
}
/** Every value the model was given, and every change told. */
const told = (page: Page) => [page.emitted('update:modelValue') ?? [], page.emitted('change') ?? []]

describe('a dropdown', () => {
    it('opens by a press, on the chosen row, and closes by another', async () => {
        const page = show()
        expect(opener(page).attributes('aria-expanded')).toBe('false')
        expect(isOpen(page)).toBe(false)
        await opener(page).trigger('click')
        expect(opener(page).attributes('aria-expanded')).toBe('true')
        expect(opener(page).attributes('aria-controls')).toBe(page.find('[role="listbox"]').attributes('id'))
        expect(names(page)).toEqual(['alpha', 'beta', 'gate'])
        expect(active(page)).toBe('beta')
        await opener(page).trigger('click')
        expect(isOpen(page)).toBe(false)
        expect(told(page)).toEqual([[], []])
    })

    it('says which row is chosen to a screen reader, and marks it for the eye', async () => {
        const page = show()
        expect(opener(page).attributes('role')).toBe('combobox')
        expect(opener(page).attributes('aria-label')).toBe('Letter')
        expect(opener(page).text()).toBe('beta')
        await opener(page).trigger('click')
        expect(page.find('[role="listbox"]').attributes('aria-label')).toBe('Letter')
        expect(rows(page).map((o) => o.attributes('aria-selected'))).toEqual(['false', 'true', 'false'])
        expect(rows(page).map((o) => o.find('.dropdown-check').exists())).toEqual([false, true, false])
        expect(rows(page)[1].find('small').text()).toBe('the second one')
        expect(rows(page)[0].attributes('title')).toBe('The first gate')
    })

    it('shows the words for nothing chosen', () => {
        expect(opener(show({ modelValue: '', placeholder: 'Choose one' })).text()).toBe('Choose one')
    })

    it('when compact, is the icon of the chosen row, with its name for a screen reader', () => {
        const page = show({ compact: true, modelValue: 'g' })
        expect(opener(page).find('svg').exists()).toBe(true)
        expect(opener(page).find('.sr').text()).toBe('gate')
    })

    it.each(['ArrowDown', 'ArrowUp'])('opens by %s on the chosen row', async (key) => {
        const page = show()
        await press(page, key)
        expect(isOpen(page)).toBe(true)
        expect(active(page)).toBe('beta')
    })

    it('goes by the arrows, round the ends, and to an end by Home and End', async () => {
        const page = show()
        await opener(page).trigger('click')
        const stood: (string | undefined)[] = []
        for (const key of ['ArrowDown', 'ArrowDown', 'ArrowUp', 'Home', 'End']) {
            await press(page, key)
            stood.push(active(page))
        }
        expect(stood).toEqual(['gate', 'alpha', 'gate', 'alpha', 'gate'])
    })

    it('goes to the row under the pointer', async () => {
        const page = show()
        await opener(page).trigger('click')
        await rows(page)[2].trigger('pointermove')
        expect(active(page)).toBe('gate')
    })

    it('goes to the row whose name begins with the typed letters, and forgets them after a pause', async () => {
        vi.useFakeTimers()
        const page = show()
        await press(page, 'g')
        expect(isOpen(page)).toBe(true)
        expect(active(page)).toBe('gate')
        vi.advanceTimersByTime(700)
        await press(page, 'a')
        expect(active(page)).toBe('alpha')
        expect(told(page)).toEqual([[], []])
    })

    it.each(['Enter', ' '])('chooses by "%s" the row it stands on, tells it once and keeps the focus', async (key) => {
        const page = show()
        await press(page, 'ArrowDown')
        await press(page, 'ArrowDown')
        await press(page, key)
        expect(isOpen(page)).toBe(false)
        expect(told(page)).toEqual([[['g']], [['g']]])
        expect(opener(page).text()).toBe('gate')
        expect(document.activeElement).toBe(opener(page).element)
    })

    it('chooses by a press on a row', async () => {
        const page = show()
        await opener(page).trigger('click')
        await rows(page)[0].trigger('click')
        expect(isOpen(page)).toBe(false)
        expect(told(page)).toEqual([[['a']], [['a']]])
    })

    it('tells no change when the chosen row is chosen again', async () => {
        const page = show()
        await opener(page).trigger('click')
        await press(page, 'Enter')
        expect(isOpen(page)).toBe(false)
        expect(told(page)).toEqual([[], []])
    })

    it('closes by Escape without choosing, gives the focus back, and lets nothing around it close', async () => {
        const page = show({ search: 'Find a letter' })
        const around = vi.fn()
        document.body.addEventListener('keydown', around)
        await opener(page).trigger('click')
        await press(page, 'ArrowDown', 'input')
        around.mockClear()
        await press(page, 'Escape', 'input')
        expect(isOpen(page)).toBe(false)
        expect(document.activeElement).toBe(opener(page).element)
        expect(told(page)).toEqual([[], []])
        expect(around).not.toHaveBeenCalled()
        document.body.removeEventListener('keydown', around)
    })

    it('closes by Tab without choosing, and leaves the key to the browser', async () => {
        const page = show()
        await opener(page).trigger('click')
        await press(page, 'ArrowDown')
        const tab = new KeyboardEvent('keydown', { key: 'Tab', bubbles: true, cancelable: true })
        opener(page).element.dispatchEvent(tab)
        await flushPromises()
        expect(isOpen(page)).toBe(false)
        expect(tab.defaultPrevented).toBe(false)
        expect(told(page)).toEqual([[], []])
    })

    it('closes on a press outside, not on one inside', async () => {
        const page = show()
        await opener(page).trigger('click')
        await rows(page)[0].trigger('pointerdown')
        expect(isOpen(page)).toBe(true)
        document.body.dispatchEvent(new Event('pointerdown', { bubbles: true }))
        await flushPromises()
        expect(isOpen(page)).toBe(false)
        expect(told(page)).toEqual([[], []])
    })

    it('does not open while disabled, and closes when it becomes so', async () => {
        const page = show({ disabled: true })
        expect(opener(page).element.disabled).toBe(true)
        await opener(page).trigger('click')
        expect(isOpen(page)).toBe(false)
        await page.setProps({ disabled: false })
        await opener(page).trigger('click')
        expect(isOpen(page)).toBe(true)
        await page.setProps({ disabled: true })
        expect(isOpen(page)).toBe(false)
    })
})

describe('a dropdown with search', () => {
    const find = async (page: Page, words: string) => {
        await page.find('input').setValue(words)
        await flushPromises()
    }
    const opened = async () => {
        const page = show({ search: 'Find a letter' })
        await opener(page).trigger('click')
        await flushPromises()
        return page
    }

    it('has no field without it', async () => {
        const page = show()
        await opener(page).trigger('click')
        expect(page.find('input').exists()).toBe(false)
    })

    it('puts the focus in its field, which says the row it stands on', async () => {
        const page = await opened()
        expect(document.activeElement).toBe(page.find('input').element)
        expect(page.find('input').attributes('aria-label')).toBe('Find a letter')
        expect(active(page)).toBe('beta')
        expect(opener(page).attributes('aria-activedescendant')).toBeUndefined()
    })

    it('finds by parts of a name or a title, the names first', async () => {
        const page = await opened()
        await find(page, 'GATE')
        expect(names(page)).toEqual(['gate', 'alpha'])
        expect(active(page)).toBe('gate')
        await find(page, 'fir the')
        expect(names(page)).toEqual(['alpha'])
        await press(page, 'Enter', 'input')
        expect(told(page)).toEqual([[['a']], [['a']]])
    })

    it('says that nothing has this name, and then chooses nothing', async () => {
        const page = await opened()
        await find(page, 'zz')
        expect(rows(page)).toEqual([])
        expect(page.find('[role="status"]').text()).toBe('Nothing of this name.')
        expect(page.find('input').attributes('aria-activedescendant')).toBeUndefined()
        await press(page, 'Enter', 'input')
        expect(isOpen(page)).toBe(true)
        expect(told(page)).toEqual([[], []])
    })

    it('leaves the space bar, Home and End to the field', async () => {
        const page = await opened()
        for (const key of [' ', 'Home', 'End']) {
            const event = new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true })
            page.find('input').element.dispatchEvent(event)
            await flushPromises()
            expect(event.defaultPrevented).toBe(false)
        }
        expect(active(page)).toBe('beta')
        expect(told(page)).toEqual([[], []])
    })

    it('forgets what was sought when opened again', async () => {
        const page = await opened()
        await find(page, 'alp')
        await press(page, 'Escape', 'input')
        await opener(page).trigger('click')
        await flushPromises()
        expect(page.find('input').element.value).toBe('')
        expect(names(page)).toEqual(['alpha', 'beta', 'gate'])
    })
})
