import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import Menu from './components/Menu.vue'

vi.mock('@inertiajs/vue3', () => ({ Link: { props: ['href'], template: '<a :href="href"><slot /></a>' } }))
enableAutoUnmount(afterEach)

describe('the menu behind three dots', () => {
    const show = (act = vi.fn()) => ({ act, page: mount(Menu, { props: { label: 'x', items: [{ name: 'Go', href: '/go' }, { name: 'Off', disabled: true }, { name: 'End', act }] }, attachTo: document.body }) })
    const focused = () => document.activeElement?.textContent

    it('is walked by the arrows, past what is off, and gives the focus back', async () => {
        const { page } = show()
        await page.find('button').trigger('click')
        await page.vm.$nextTick()
        expect(focused()).toBe('Go')
        await page.find('.menu').trigger('keydown', { key: 'ArrowDown' })
        expect(focused()).toBe('End')
        await page.find('.menu').trigger('keydown', { key: 'ArrowDown' })
        expect(focused()).toBe('Go')
        await page.find('.menu').trigger('keydown', { key: 'Escape' })
        expect(page.find('[role="menu"]').exists()).toBe(false)
        expect(document.activeElement).toBe(page.find('.menu-button').element)
    })

    it('does what was chosen and closes, as a press beside it does', async () => {
        const { page, act } = show()
        await page.find('button').trigger('click')
        await page.findAll('[role="menuitem"]')[2].trigger('click')
        expect(act).toHaveBeenCalledOnce()
        expect(page.find('[role="menu"]').exists()).toBe(false)
        await page.find('button').trigger('click')
        document.body.dispatchEvent(new Event('pointerdown', { bubbles: true }))
        await page.vm.$nextTick()
        expect(page.find('[role="menu"]').exists()).toBe(false)
    })

    it('is not there with nothing in it', () => {
        expect(mount(Menu, { props: { label: 'x', items: [] } }).find('button').exists()).toBe(false)
    })
})
