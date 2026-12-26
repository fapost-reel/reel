import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'
import { nextTick } from 'vue'
import NodeInputs from './components/NodeInputs.vue'
import type { Node } from './types'

enableAutoUnmount(afterEach)

describe('an input of a node', () => {
    const input = { id: 'i', kind: 'plan', digest: '0123456789', text: 'the whole <b>plan</b>', error: '', gone: false, truncated: false, binary: false, size: 1, pull: null }
    const node = { inputs: [input], attempts: [], executor: { runtime: 'claude-code', provider: '', model: '' }, instructionVersion: '' } as unknown as Node
    const dialog = () => document.querySelector<HTMLElement>('[role="dialog"]')

    it('is read in a window over the page, as text, and closed by Escape or beside it', async () => {
        const page = mount(NodeInputs, { attachTo: document.body, props: { node, baseCommit: 'abc' } })
        const open = page.findAll('button').find((b) => b.text().startsWith('Open'))!
        expect(dialog()).toBeNull()
        await open.trigger('click')
        expect(dialog()!.textContent).toContain('the whole <b>plan</b>')
        dialog()!.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }))
        await nextTick()
        expect(dialog()).toBeNull()
        await open.trigger('click')
        document.querySelector<HTMLElement>('.window-shade')!.click()
        await nextTick()
        expect(dialog()).toBeNull()
    })
})
