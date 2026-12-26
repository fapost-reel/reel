import { enableAutoUnmount, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, describe, expect, it, vi } from 'vitest'
import QuestionCard from './components/QuestionCard.vue'

vi.mock('@inertiajs/vue3', () => ({ router: { post: vi.fn() } }))
enableAutoUnmount(afterEach)

const questions = [{ id: 'q1', text: 'Which way?', options: ['short', 'long'], recommended: 'short', reason: '' }]
const card = (draft: { id: string; choice: string }[] | null) => mount(QuestionCard, { props: { questions, draft, stop: 7, busy: false } })

describe('a question card under a live page', () => {
    it('keeps what the person typed when an agent’s draft arrives', async () => {
        const page = card(null)
        await page.find('input.own').setValue('my own way')
        await page.setProps({ draft: [{ id: 'q1', choice: 'long' }] })
        await page.find('.actions button').trigger('click')
        expect(page.emitted('answer')).toEqual([[[{ id: 'q1', choice: 'my own way' }]]])
    })

    it('fills an untouched card with the draft, and another stop anew', async () => {
        const page = card(null)
        await page.setProps({ draft: [{ id: 'q1', choice: 'long' }] })
        expect(page.findAll('.option')[1].attributes('aria-pressed')).toBe('true')
        await page.findAll('.option')[0].trigger('click')
        await page.setProps({ stop: 8 })
        expect(page.findAll('.option')[1].attributes('aria-pressed')).toBe('true')
        expect(router.post).not.toHaveBeenCalled()
    })
})
