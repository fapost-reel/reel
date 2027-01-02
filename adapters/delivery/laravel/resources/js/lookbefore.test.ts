import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import Dock from './components/Dock.vue'
import { ready } from './diff'
import { forgeWords } from './forge'
import { what, why } from './history'
import type { FileChange, Intervention, Preview, Waiting } from './types'

enableAutoUnmount(afterEach)
afterEach(() => vi.unstubAllGlobals())

const file = (path: string, more: Partial<FileChange> = {}): FileChange => ({ path, added: 1, removed: 1, lines: '@@ -1 +1 @@\n-old\n+new\n', unshown: '', leavable: false, unrelated: false, ...more })
const doc = '.ai/knowledge/features/a.md'
const bound = '.ai/knowledge/adr/0001-b.md'
const preview: Preview = {
    base: 'main', error: '', repository: 'github.com/o/n', account: 'ada', branch: 'reel/a-1', title: 'Add the thing', body: 'Body.', leftOut: [], digest: 'a'.repeat(64), to: 'pull_request',
    words: { title: 'Add the thing', text: 'Body.' }, own: 'b'.repeat(64),
    changes: [
        file('a.go', { lines: '@@ -3,2 +3,3 @@ func x\n same\n--- <img src=x onerror=alert(1)>\n+++ <b>new</b>\n+@@ -9 +9 @@\n\\ No newline at end of file\n@@ -20 +21 @@\n-y\n+z\n', added: 3, removed: 2 }),
        file('logo.png', { lines: '', unshown: 'Git takes it for a binary file, so there are no lines to show.' }),
        file(doc, { leavable: true }),
        file(bound, { leavable: true, unrelated: true }),
        file('.ai/knowledge/RULES.md', { unrelated: true }),
    ],
}
const waiting: Waiting = { need: 'send', reason: 'send', stage: 'ship', node: 'n5', stop: 40, raised: '', higher: false, questions: [], error: '' }

async function dock(got: Preview | Promise<Preview> = preview) {
    vi.stubGlobal('fetch', vi.fn(async () => ({ ok: true, json: async () => got })))
    const page = mount(Dock, { props: { waiting, runClass: 'T1', busy: false, address: '/projects/p/runs/r' }, attachTo: document.body })
    await flushPromises()
    return page
}
type Page = Awaited<ReturnType<typeof dock>>
const button = (page: Page, text: string) => page.findAll('button').find((b) => b.text() === text)!
const row = (page: Page, path: string) => page.findAll('.sent-files > li').find((li) => li.find('summary code').text() === path)!
async function open(page: Page, path: string) {
    const details = row(page, path).find('details')
    ;(details.element as HTMLDetailsElement).open = true
    await details.trigger('toggle')
    return details
}

describe('the lines of what is sent', () => {
    it('reads a patch by its marks alone, whatever the file says', () => {
        expect(ready(preview.changes[0].lines)).toEqual([
            { kind: 'gap', text: '' },
            { kind: 'same', text: 'same' },
            { kind: 'del', text: '-- <img src=x onerror=alert(1)>' },
            { kind: 'add', text: '++ <b>new</b>' },
            { kind: 'add', text: '@@ -9 +9 @@', open: true },
            { kind: 'gap', text: '' },
            { kind: 'del', text: 'y' },
            { kind: 'add', text: 'z' },
        ])
        expect(ready('@@ -0,0 +1,2 @@\n+\n+a\r\n')).toEqual([{ kind: 'add', text: '' }, { kind: 'add', text: 'a\r' }])
        expect(ready('')).toEqual([])
    })

    it('shows them in two groups as text, drawn once a file is opened', async () => {
        const page = await dock()
        expect(page.findAll('.send-preview dt').map((d) => d.text()).slice(-2)).toEqual(['Files', 'Knowledge'])
        expect(page.findAll('.sent-files').map((ul) => ul.findAll('summary code').map((c) => c.text()))).toEqual([['a.go', 'logo.png'], [doc, bound, '.ai/knowledge/RULES.md']])
        expect(row(page, 'a.go').find('summary').text()).toContain('+3')
        expect(page.find('.diff').exists()).toBe(false)
        const opened = await open(page, 'a.go')
        expect(opened.findAll('.diff li').map((li) => li.classes()[0])).toEqual(['gap', 'same', 'del', 'add', 'add', 'gap', 'del', 'add'])
        expect(opened.text()).toContain('++ <b>new</b>')
        expect(page.find('.send-preview img, .send-preview b').exists()).toBe(false)
        const binary = await open(page, 'logo.png')
        expect(binary.text()).toContain('a binary file')
        expect(binary.find('.diff').exists()).toBe(false)
    })
})

describe('a document is left out', () => {
    it('is chosen already where it is not for this change, and the press names what was chosen', async () => {
        const page = await dock()
        const ticked = () => page.findAll<HTMLInputElement>('input[type=checkbox]').map((i) => i.element.checked)
        // Code, and a document that was verified with it, cannot be chosen.
        expect(page.findAll('input[type=checkbox]')).toHaveLength(2)
        expect(ticked()).toEqual([false, true])
        expect(row(page, bound).text()).toContain('Not for this change')
        expect(row(page, doc).text()).not.toContain('Not for this change')
        expect(page.text()).toContain('Until you press this, they are sent too.')
        await row(page, doc).find('input').setValue(true)
        await button(page, 'Leave out 2 documents').trigger('click')
        expect(page.emitted('act')).toEqual([['leave-out', { node: 'n5', stop: 40, documents: [bound, doc] }]])
        await row(page, doc).find('input').setValue(false)
        await row(page, bound).find('input').setValue(false)
        expect(button(page, 'Leave out the document').attributes('disabled')).toBeDefined()
    })

    it('is not offered where nothing can be left out', async () => {
        const page = await dock({ ...preview, changes: preview.changes.map((c) => ({ ...c, leavable: false })) })
        expect(page.find('input[type=checkbox]').exists()).toBe(false)
        expect(page.text()).not.toContain('Leave')
        expect(row(page, bound).text()).toContain('Not for this change')
    })
})

describe('the work is sent back', () => {
    it('asks for words, and sends nothing else while they are written', async () => {
        const page = await dock()
        await button(page, 'Send back').trigger('click')
        expect(button(page, 'Send')).toBeUndefined()
        expect(button(page, 'Edit the text').attributes('disabled')).toBeDefined()
        expect(button(page, 'Leave out the document').attributes('disabled')).toBeDefined()
        expect(document.activeElement).toBe(page.find('textarea').element)
        expect(button(page, 'Send back the code').attributes('disabled')).toBeDefined()
        await page.find('textarea').setValue('  ')
        expect(button(page, 'Send back the code').attributes('disabled')).toBeDefined()
        await page.find('textarea').setValue(' The sum is wrong.\n')
        // Why is asked as at every other stop.
        expect(button(page, 'Send back the code').attributes('disabled')).toBeDefined()
        await button(page, 'Why is it sent back?').trigger('click')
        await page.findAll('[role=option]').find((o) => o.text() === 'The result is wrong')!.trigger('click')
        await button(page, 'Send back the code').trigger('click')
        await button(page, 'Change the code').trigger('click')
        await page.findAll('[role=option]').find((o) => o.text() === 'Write the knowledge again')!.trigger('click')
        await button(page, 'Send back the knowledge').trigger('click')
        expect(page.emitted('act')).toEqual([
            ['send-back', { node: 'n5', stop: 40, kind: 'change', words: 'The sum is wrong.', cause: 'wrong_result' }],
            ['send-back', { node: 'n5', stop: 40, kind: 'knowledge', words: 'The sum is wrong.', cause: 'wrong_result' }],
        ])
        await button(page, 'Keep it').trigger('click')
        expect(page.find('textarea').exists()).toBe(false)
        expect(button(page, 'Send').attributes('disabled')).toBeUndefined()
    })

    it('is not offered for a release, which is changed through its notes', async () => {
        let told = (_: Preview) => {}
        const page = await dock(new Promise<Preview>((resolve) => (told = resolve)))
        // Nor while it is not known whether it is one.
        expect(button(page, 'Send')).toBeDefined()
        expect(button(page, 'Send back')).toBeUndefined()
        told({ ...preview, release: true })
        await flushPromises()
        expect(button(page, 'Send').attributes('disabled')).toBeUndefined()
        expect(button(page, 'Send back')).toBeUndefined()
    })
})

describe('the decisions are told', () => {
    it.each([
        ['leave_out', 'Leave the document out of what is sent?', doc, 'left ' + doc + ' out of what is sent', ''],
        ['rework', 'Send the change back?', 'rework', 'sent the change back', 'The sum is wrong.'],
        ['rework', 'Send the knowledge back?', 'rework', 'sent the knowledge back', 'The sum is wrong.'],
    ])('%s: %s', (kind, question, choice, said, because) => {
        const entry: Intervention = { at: '', by: 'person', stage: 'ship', kind, question, choice, reason: because, for: '' }
        expect(what(entry, forgeWords())).toBe(said)
        expect(why(entry)).toBe(because)
    })
})
