import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick, ref, type Ref } from 'vue'
import answered from './knowledge.fixture.json?raw'
import type { Doc, Held, Kept, Read, SentSet } from './knowledge'
import Knowledge from './pages/Knowledge.vue'

const server = vi.hoisted(() => ({ ask: vi.fn(), connection: undefined as unknown as Ref<string>, request: undefined as undefined | (() => { only: string[] }) }))
vi.mock('./socket', () => ({
    frameProps: ['runs'],
    useLive: (followed: { request(): { only: string[] } }) => {
        server.request = followed.request
        return server.connection
    },
}))
vi.mock('./actions', async (original) => ({ ...(await original<typeof import('./actions')>()), ask: server.ask }))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { post: vi.fn() },
    usePage: () => ({ url: '/' }),
}))
enableAutoUnmount(afterEach)

// The handler's own answer: a Go test holds the file to it.
const fixture = () => JSON.parse(answered) as { documents: Read; set: SentSet }
const RULES = 'rule-payments'
const BASKET = 'adr-basket'
const API = 'convention-api'

let answer: Read
beforeEach(() => {
    sessionStorage.clear()
    // The tab of the decisions, which these tests are about.
    localStorage.setItem('reel.knowledge.deciding', 'yes')
    document.body.innerHTML = ''
    answer = fixture().documents
    server.connection = ref('live')
    server.ask.mockReset().mockImplementation(async () => structuredClone(answer))
    vi.mocked(router.post).mockReset()
    vi.useRealTimers()
})

const frame = {
    projects: [], project: { id: 'p', name: 'shop', path: '/shop' }, autopilot: { position: 'free' as const, suspended: '', reach: 'merge' as const },
    runs: [], now: '2026-12-24T09:05:00Z',
}
const layout = { template: '<div><slot name="title" /><slot /><slot name="dock" /></div>' }
async function show(set: SentSet | null = null) {
    const page = mount(Knowledge, { props: { ...frame, set }, attachTo: document.body, global: { stubs: { AppLayout: layout } } })
    await flushPromises()
    return page
}
type Page = Awaited<ReturnType<typeof show>>

const doc = (id: string, more: Partial<Doc> = {}): Doc => ({ ...answer.docs.find((d) => d.id === id)!, ...more })
const change = (id: string, more: Partial<Doc>) => (answer = { ...answer, docs: answer.docs.map((d) => (d.id === id ? { ...d, ...more } : d)) })
const free = () => {
    change(BASKET, { held: null })
    answer = { ...answer, holding: [] }
}
const title = (id: string) => answer.docs.find((d) => d.id === id)!.title
const row = (page: Page, id: string) => page.findAll('.know-row').find((r) => r.find('b').text() === title(id))!
const item = (page: Page, id: string) => row(page, id).find('.know-item')
/** The buttons of a row, by their words; what a wide screen decides by. */
const acts = (page: Page, id: string) => row(page, id).findAll('.know-act').map((b) => b.text())
const button = (page: Page, name: string) => page.findAll('button').find((b) => b.text() === name)
const open = async (page: Page, id: string) => {
    await item(page, id).trigger('click')
    await flushPromises()
}
const press = async (page: Page, id: string, name: string) => {
    await open(page, id)
    await button(page, name)!.trigger('click')
}
const sendButton = (page: Page) => page.find<HTMLButtonElement>('.know-send .btn')
const posted = () => vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])
async function answers(errors?: Record<string, string>) {
    const options = vi.mocked(router.post).mock.lastCall![2]!
    if (errors) options.onError!(errors)
    else options.onSuccess!({} as never)
    options.onFinish!({} as never)
    await flushPromises()
}
const marked = (page: Page, id: string) => row(page, id).find('.status').text()

describe('a document on the knowledge page', () => {
    it('is shown whole and word for word, as text', async () => {
        const page = await show()
        await open(page, RULES)
        expect(page.find('.know-doc pre').element.textContent).toBe(doc(RULES).text)
        expect(document.querySelector('.know script, .know img')).toBeNull()
        await open(page, API)
        const whole = page.findAll('.know-doc pre').map((p) => p.element.textContent)
        expect(whole).toContain(doc(API).linked)
        expect(page.find('.know-doc .diff').text()).toContain('pages of 100')
        expect(page.find('.know-doc .diff').text()).toContain('pages of 50')
    })

    it('shows the linked file of a proposal whole under its own text', async () => {
        change(RULES, { source: 'docs/pay.md', linked: '<b>a refund</b>\n' })
        const page = await show()
        await open(page, RULES)
        expect(page.findAll('.know-doc pre').map((p) => p.element.textContent)).toEqual([doc(RULES).text, '<b>a refund</b>\n'])
        expect(document.querySelector('.know b b')).toBeNull()
    })

    it('has the whole file in the place of a difference that cannot be had', async () => {
        for (const [more, says] of [
            [{ hadOld: false, old: '' }, 'git keeps the approved text no more'],
            [{ state: 'unrecorded', hadOld: false, old: '' }, 'Nobody has approved a text of this file'],
        ] as const) {
            answer = fixture().documents
            change(API, more)
            const page = await show()
            await open(page, API)
            expect(page.find('.know-doc .diff').exists()).toBe(false)
            expect(page.find('.know-doc').text()).toContain(says)
            expect(page.find('.know-doc pre').element.textContent).toBe(doc(API).linked)
            page.unmount()
        }
    })

    it('shows what changed in a long file too', async () => {
        const rows = (text: string, n = 2100) => Array.from({ length: n }, (_, i) => text + i + '\n').join('')
        // All of it is another: what goes is shown before what comes.
        change(API, { old: 'Keep.\n' + rows('a') + 'Gone.\n', linked: 'Keep.\n' + rows('b') })
        const page = await show()
        await open(page, API)
        const shown = (page: Page, kind: string) => page.findAll('.know-doc .diff .' + kind + ' code').map((c) => c.text())
        expect(shown(page, 'del')).toHaveLength(2101)
        expect(shown(page, 'del').at(-1)).toBe('Gone.')
        expect(shown(page, 'add')).toHaveLength(2100)
        expect(shown(page, 'same')).toEqual(['Keep.'])
        page.unmount()
        // One line of it is: the rest is the same before and after.
        change(API, { old: rows('a') + 'Gone.\n' + rows('c'), linked: rows('a') + rows('c') })
        const other = await show()
        await open(other, API)
        expect(shown(other, 'del')).toEqual(['Gone.'])
        expect(shown(other, 'add')).toEqual([])
        expect(shown(other, 'same')).toEqual(['a2097', 'a2098', 'a2099', 'c0', 'c1', 'c2'])
    })

    it('says why a verdict is not offered, and offers none but what the answer names', async () => {
        change(RULES, { verdicts: ['reject'], why: 'It is not UTF-8 text.' })
        const page = await show()
        await open(page, RULES)
        expect(button(page, 'Accept')).toBeUndefined()
        expect(button(page, 'Not this domain')).toBeDefined()
        expect(page.find('.know-doc').text()).toContain('It is not UTF-8 text.')
    })

    it('says that a type is missing, with the reason', async () => {
        change(RULES, { type: '' })
        const page = await show()
        await open(page, RULES)
        expect(page.findAll('.nod').map((n) => n.attributes('title'))).toEqual(Array(2).fill('The document names no type'))
    })
})

const kept = (path: string, title: string, more: Partial<Kept> = {}): Kept => ({
    path: '.ai/knowledge/' + path, id: path, type: '', title, domains: [], text: '---\nid: ' + path + '\n---\n# ' + title + '\n', source: '', state: '', linked: '', binds: [], total: 0,
    shown: 's-' + path, head: '---\nid: ' + path + '\n---\n', fixed: '', held: null, ...more,
})
const names = (page: Page) => page.findAll('.know-tree .arts-item').map((i) => i.text())
const inForce = async (set: SentSet | null = null) => {
    localStorage.setItem('reel.knowledge.deciding', 'no')
    return show(set)
}

describe('the knowledge in force', () => {
    beforeEach(() => {
        answer = { ...answer, kept: [
            kept('GLOSSARY.md', 'Glossary'), kept('adr/1-old.md', 'First'), kept('adr/2-new.md', 'Second', { text: '# Second\n\nSee [the first](1-old.md#why), [a page](https://x.test) and [the code](../../main.go).\n' }),
            kept('features/pay.md', 'Payments', { type: 'feature', text: '---\nid: x\n---\n# Payments\n\nThree tries.\n' }), kept('features/find.md', 'Finding'),
        ] }
    })

    it('stands first, as a tree, with the newest decision above', async () => {
        localStorage.clear()
        const page = await show()
        expect(names(page)).toEqual(['Glossary', 'Second', 'First', 'Finding', 'Payments'])
        expect(page.findAll('.know-tree summary').map((s) => s.text())).toEqual(['Decisions 2', 'Features 2'])
        expect(page.find('.know-send').exists()).toBe(false)
        expect(page.find('.seg .know-count').text()).toBe(String(answer.docs.length))
        await page.findAll('.seg button')[1].trigger('click')
        expect(page.find('.know-tree').exists()).toBe(false)
        expect(page.find('.know-send').exists()).toBe(true)
    })

    it('is read without its front matter and with its title once', async () => {
        const page = await inForce()
        await page.findAll('.know-tree .arts-item')[4].trigger('click')
        expect(page.find('.know-doc h2').text()).toBe('Payments')
        expect(page.find('.prose').text()).toBe('Three tries.')
        expect(document.activeElement).toBe(page.find('.know-doc h2').element)
    })

    it('leads to another document in force and to the web, and to nothing else', async () => {
        const page = await inForce()
        await page.findAll('.know-tree .arts-item')[1].trigger('click')
        expect(page.findAll('.prose a').map((a) => a.attributes('href'))).toEqual(['https://x.test'])
        const [first, ...more] = page.findAll('.prose .prose-link')
        expect(more).toHaveLength(0)
        await first.trigger('click')
        await flushPromises()
        expect(page.find('.know-doc h2').text()).toBe('First')
    })

    it('is found by any of its words', async () => {
        const page = await inForce()
        await page.find('.know-tree input').setValue('TRIES three')
        expect(names(page)).toEqual(['Payments'])
        await page.find('.know-tree input').setValue('nowhere')
        expect(page.find('.know-tree').text()).toContain('Nothing holds these words.')
    })

    it('begins with a long shelf folded, and a search opens it', async () => {
        answer.kept = [...Array.from({ length: 16 }, (_, i) => kept('adr/' + i + '.md', 'Choice ' + i)), kept('features/pay.md', 'Payments')]
        const page = await inForce()
        const open = () => page.findAll('.know-tree details').map((d) => (d.element as HTMLDetailsElement).open)
        expect(open()).toEqual([false, true])
        await page.find('.know-tree input').setValue('choice 1')
        expect(open()).toEqual([true])
    })

    it('shows the linked file and leads to its decision', async () => {
        answer.kept = [kept('conventions/api.md', 'API', { source: 'docs/api.md', state: 'changed', linked: '# API\n\n- pages of 50\n' })]
        const page = await inForce()
        expect(page.find('.know-text li').text()).toBe('pages of 50')
        await page.find('.know-text .know-note button').trigger('click')
        expect(page.find('.know-list').exists()).toBe(true)
    })

    it('says that there is none', async () => {
        answer.kept = []
        expect((await inForce()).text()).toContain('No knowledge in force')
    })
})

describe('an edit of a document in force', () => {
    const PAY = '.ai/knowledge/features/pay.md'
    const HEAD = '---\nid: feature-pay\nsummary: "Оплата: як є"\n---\n'
    const WAS = '# Payments\n\nThree tries.\n'
    const NEW = '# Payments\n\nFour tries.\n'
    const pay = (more: Partial<Kept> = {}) => kept('features/pay.md', 'Payments', { id: 'feature-pay', type: 'feature', head: HEAD, text: HEAD + WAS, ...more })
    const has = (...docs: Kept[]) => (answer = { ...answer, holding: [], kept: docs })
    const by = (set: string, more: Partial<Held> = {}): Held => ({ set, verdict: 'edit', state: 'opened', underWay: false, reason: '', url: 'https://github.com/o/r/pull/9', number: 9, branch: 'task/k', ...more })
    const sent = (id: string, more: Partial<SentSet> = {}): SentSet => ({
        ...fixture().set, id, state: 'opened', reason: '', decisions: [{ id: 'feature-pay', path: PAY, verdict: 'edit', shown: 's-features/pay.md' }], ...more,
    })
    const click = async (page: Page, name: string) => {
        await button(page, name)!.trigger('click')
        await flushPromises()
    }
    const field = (page: Page) => page.find<HTMLTextAreaElement>('.know-edit textarea')
    /** A reading made anew, as after the connection came back. */
    const again = async () => {
        server.connection.value = 'reconnecting'
        await nextTick()
        server.connection.value = 'live'
        await flushPromises()
    }
    const write = async (page: Page, text = NEW) => {
        await click(page, 'Edit')
        await field(page).setValue(text)
    }
    const drafts = () => JSON.parse(sessionStorage.getItem('reel.knowledge.edits.p') ?? '{}') as Record<string, { text: string; shown: string; again: string }>
    beforeEach(() => has(pay()))

    it('begins with the text under the front matter, is shown as a difference and goes out as it was written', async () => {
        const page = await inForce()
        await click(page, 'Edit')
        expect(field(page).element.value).toBe(WAS)
        expect(document.activeElement).toBe(field(page).element)
        expect(page.find('.know-edit').text()).toContain('Reel keeps the front matter as it is')
        expect(button(page, 'See the difference')!.attributes('disabled')).toBeDefined()
        await field(page).setValue(NEW)
        // Only what was seen as a difference can be sent.
        expect(button(page, 'Send the edit')).toBeUndefined()
        await click(page, 'See the difference')
        expect(page.findAll('.know-edit .diff :is(.add, .del) code').map((c) => c.text())).toEqual(['Three tries.', 'Four tries.'])
        expect(page.find('.know-edit').text()).toContain('One pull request, merged once checks pass.')
        expect(posted()).toEqual([])
        await click(page, 'Send the edit')
        expect(posted()).toEqual([['/projects/p/knowledge/decisions', { decisions: [{ id: 'feature-pay', path: PAY, verdict: 'edit', shown: 's-features/pay.md', again: '', text: NEW }] }]])
    })

    it('is kept until the main branch has it, whatever became of its sending', async () => {
        const page = await inForce()
        await write(page)
        expect(names(page)[0]).toContain('Edited, not sent')
        await click(page, 'See the difference')
        await click(page, 'Send the edit')
        const set = sent('e1', { state: 'sending', underWay: true })
        await page.setProps({ set })
        await answers()
        expect(page.find('.set-change').text()).toContain('Sending your edit of feature-pay')
        expect(field(page).exists()).toBe(false)
        expect(page.find('.know-edit').text()).toContain('Your edit is not merged yet.')
        expect(button(page, 'Edit again')).toBeUndefined()
        expect(page.find('.prose').text()).toContain('Three tries.')
        expect(names(page)[0]).toContain('Edited, not merged')
        // The push was refused: the text is there, also after the page was loaded anew.
        await page.setProps({ set: sent('e1', { state: 'failed', reason: 'The push was refused.' }) })
        await flushPromises()
        expect(page.find('.set-change').text()).toContain('Your edit of feature-pay was not sent through')
        page.unmount()
        const later = await inForce()
        await click(later, 'Edit')
        expect(field(later).element.value).toBe(NEW)
        // Merged: there is nothing left to send.
        has(pay({ text: HEAD + NEW, shown: 's2' }))
        await again()
        expect(drafts()).toEqual({})
        expect(names(later)[0]).toBe('Payments')
    })

    it('says why it was refused beside the button, and keeps the text', async () => {
        const page = await inForce()
        await write(page)
        for (const [errors, says] of [
            [{ decisions: 'The edit adds what looks like a secret: GitHub token; take it out.' }, 'The edit adds what looks like a secret'],
            [{ held: 'feature-pay' }, 'An earlier edit of it is not merged yet.'],
        ] as const) {
            await click(page, 'See the difference')
            await click(page, 'Send the edit')
            await answers(errors)
            expect(page.find('.know-edit [role="alert"]').text()).toContain(says)
            expect(page.find('.know-top [role="alert"]').exists()).toBe(false)
            await click(page, 'Back to the text')
            expect(field(page).element.value).toBe(NEW)
        }
        await field(page).setValue(NEW + 'More.\n')
        expect(page.find('.know-edit [role="alert"]').exists()).toBe(false)
    })

    it('is not sent over a text that was changed since, until it was compared with that one', async () => {
        const page = await inForce()
        await write(page)
        await click(page, 'See the difference')
        has(pay({ text: HEAD + WAS + 'Theirs.\n', shown: 's2' }))
        await again()
        expect(page.find('.know-edit').text()).toContain('This document was changed on the main branch since you began.')
        expect(button(page, 'Send the edit')).toBeUndefined()
        expect(page.find('.know-edit .diff').exists()).toBe(false)
        expect(field(page).element.value).toBe(NEW)
        await click(page, 'Compare with the text of now')
        expect(page.findAll('.know-edit .diff .del code').map((c) => c.text())).toContain('Theirs.')
        await click(page, 'Send the edit')
        expect(posted()[0]![1]).toMatchObject({ decisions: [{ shown: 's2', text: NEW }] })
    })

    it('leaves the edit of another document open when it is taken', async () => {
        has(pay(), kept('features/tax.md', 'Taxes', { id: 'feature-tax', type: 'feature', head: HEAD, text: HEAD + 'Tax.\n' }))
        const page = await inForce()
        await write(page)
        await click(page, 'See the difference')
        await click(page, 'Send the edit')
        await page.findAll('.know-tree .arts-item').find((i) => i.text().includes('Taxes'))!.trigger('click')
        await flushPromises()
        await click(page, 'Edit')
        expect(field(page).element.value).toBe('Tax.\n')
        await answers()
        expect(field(page).element.value).toBe('Tax.\n')
        expect(document.activeElement).toBe(field(page).element)
    })

    it('passes over the one set it was pressed on, and no newer one', async () => {
        has(pay({ held: by('e1', { reason: 'The checks failed.' }) }))
        const page = await inForce()
        expect(page.find('.know-edit').text()).toContain('The checks failed.')
        expect(page.find('.know-edit a').text()).toBe('Pull request #9')
        expect(button(page, 'Edit')).toBeUndefined()
        await click(page, 'Edit again')
        expect(field(page).element.value).toBe(WAS)
        await field(page).setValue(NEW)
        expect(drafts()[PAY]!.again).toBe('e1')
        await click(page, 'See the difference')
        await click(page, 'Send the edit')
        expect(posted()[0]![1]).toMatchObject({ decisions: [{ again: 'e1' }] })
        await answers()
        has(pay({ held: by('e2') }))
        await again()
        expect(field(page).exists()).toBe(false)
        await click(page, 'Edit again')
        expect(field(page).element.value).toBe(NEW)
        expect(drafts()[PAY]!.again).toBe('e2')
    })

    it('goes when it is discarded or is the text there is, and stays when it is closed', async () => {
        const page = await inForce()
        await write(page)
        await click(page, 'Close')
        expect(field(page).exists()).toBe(false)
        expect(document.activeElement).toBe(button(page, 'Edit')!.element)
        await click(page, 'Edit')
        expect(field(page).element.value).toBe(NEW)
        await field(page).setValue(WAS)
        expect(drafts()).toEqual({})
        await field(page).setValue(NEW)
        await click(page, 'Discard the edit')
        expect(drafts()).toEqual({})
        await click(page, 'Edit')
        expect(field(page).element.value).toBe(WAS)
    })

    it('is given back when its document is in force no more', async () => {
        const page = await inForce()
        await write(page, '<b>mine</b>')
        for (const docs of [[kept('RULES.md', 'Rules', { id: '', head: '' })], [pay({ fixed: 'Its text is in the file it links.' })]]) {
            has(...docs)
            await again()
            expect(page.find('.know-top pre').element.textContent).toBe('<b>mine</b>')
            expect(page.find('.know-top').text()).toContain('Payments can no longer be edited here')
        }
        await click(page, 'Discard the edit')
        expect(page.find('.know-top pre').exists()).toBe(false)
        expect(drafts()).toEqual({})
    })

    it('can be written and not sent while the forge is silent, which says nothing of a change', async () => {
        const page = await inForce()
        await write(page)
        page.unmount()
        answer = { ...answer, stale: true, why: '', kept: [pay({ text: HEAD + 'older\n', shown: 's0' })] }
        const silent = await inForce()
        await click(silent, 'Edit')
        expect(silent.find('.know-edit').text()).not.toContain('was changed on the main branch')
        await field(silent).setValue(NEW + 'More.\n')
        await click(silent, 'See the difference')
        expect(button(silent, 'Send the edit')!.attributes('disabled')).toBeDefined()
        expect(silent.find('.know-edit').text()).toContain('GitHub did not answer.')
        answer = { ...answer, stale: false, kept: [] }
        answer.stale = true
        await again()
        expect(silent.find('.know-top pre').exists()).toBe(false)
        expect(drafts()[PAY]!.text).toBe(NEW + 'More.\n')
    })

    it('is not offered where the text or the rules take none, with the reason', async () => {
        has(pay({ fixed: 'Its text is in the file it links, docs/pay.md: edit that one in your project.' }))
        const fixed = await inForce()
        expect(button(fixed, 'Edit')).toBeUndefined()
        expect(fixed.find('.know-edit').text()).toContain('docs/pay.md')
        fixed.unmount()
        has(pay())
        answer.why = 'Git.flow is staging.'
        const ruled = await inForce()
        expect(button(ruled, 'Edit')).toBeUndefined()
        expect(ruled.find('.know-edit').text()).toContain('Git.flow is staging.')
    })

    it('says of a decision that another one is a new document', async () => {
        has(kept('RULES.md', 'Rules', { id: '', head: '', text: WAS }), kept('adr/1-old.md', 'First', { type: 'adr' }))
        const page = await inForce()
        await click(page, 'Edit')
        expect(page.find('.know-doc h2').text()).toBe('Rules')
        expect(page.find('.know-edit').text()).not.toContain('front matter')
        expect(page.find('.know-edit').text()).not.toContain('is a new document')
        await page.findAll('.know-tree .arts-item')[1]!.trigger('click')
        await click(page, 'Edit')
        expect(page.find('.know-edit').text()).toContain('A decision that changes is a new document. Mend only its words here.')
    })

    it('that was left open because the text was changed says so until it is compared again', async () => {
        const page = await inForce()
        await write(page)
        await page.setProps({ set: sent('e1', { reason: 'Changed on the default branch since you saw it, so it was not merged: feature-pay.' }) })
        has(pay({ text: HEAD + 'theirs\n', shown: 's2' }))
        await again()
        expect(page.find('.set-change').text()).toContain('so it was not merged')
        await click(page, 'Compare with the text of now')
        expect(page.find('.set-change').exists()).toBe(false)
    })

    it('shows what a long text takes away too', async () => {
        has(pay({ text: HEAD + 'a\n'.repeat(3000) + 'Theirs.\n' }))
        const page = await inForce()
        await write(page, 'b\n'.repeat(3000))
        await click(page, 'See the difference')
        const gone = page.findAll('.know-edit .diff .del code').map((c) => c.text())
        expect(gone).toHaveLength(3001)
        expect(gone.at(-1)).toBe('Theirs.')
        expect(page.findAll('.know-edit .diff .add')).toHaveLength(3000)
    })
})

describe('the list', () => {
    it('has buttons in the open document’s row alone, and elsewhere says the decision or nothing', async () => {
        free()
        const page = await show()
        await open(page, RULES)
        expect(page.findAll('.know-acts')).toHaveLength(1)
        expect(acts(page, RULES)).toEqual(['Accept', 'Not this domain'])
        expect(acts(page, API)).toEqual([])
        // "Undecided" is there for a narrow screen only, which has no buttons in the list.
        expect(row(page, API).find('.status').classes()).toContain('unsaid')

        await row(page, RULES).findAll('.know-act')[0]!.trigger('click')
        expect(row(page, RULES).findAll('.know-act').map((b) => b.attributes('aria-pressed'))).toEqual(['true', 'false'])
        await open(page, API)
        expect(acts(page, RULES)).toEqual([])
        expect(marked(page, RULES)).toBe('Accept')
        expect(row(page, RULES).find('.status').classes()).not.toContain('unsaid')
        expect(acts(page, API)).toEqual(['Keep', 'Drop'])

        await row(page, API).findAll('.know-act')[0]!.trigger('click')
        expect(marked(page, API)).toBe('Keep')
        // The same press takes the choice back.
        await row(page, API).findAll('.know-act')[0]!.trigger('click')
        expect(marked(page, API)).toBe('Undecided')
    })

    it('offers the same choices in the bar, for a narrow screen', async () => {
        const page = await show()
        await open(page, API)
        const offered = () => page.findAll('.know-bar .know-offer')
        expect(offered().map((b) => b.text())).toEqual(['Keep the link', 'Drop the link'])
        await offered()[1]!.trigger('click')
        expect(offered().map((b) => b.attributes('aria-pressed'))).toEqual(['false', 'true'])
        expect(row(page, API).findAll('.know-act').map((b) => b.attributes('aria-pressed'))).toEqual(['false', 'true'])
    })
})

describe('a sending', () => {
    it('carries the verdict with what was shown, untouched, and goes out once', async () => {
        const page = await show()
        await press(page, RULES, 'Accept')
        await press(page, API, 'Keep the link')
        expect(sendButton(page).text()).toBe('Send 2 decisions')
        await sendButton(page).trigger('click')
        await sendButton(page).trigger('click')
        expect(posted()).toEqual([['/projects/p/knowledge/decisions', { decisions: [
            { id: RULES, path: doc(RULES).path, verdict: 'accept', shown: doc(RULES).shown, again: '' },
            { id: API, path: doc(API).path, verdict: 'reviewed', shown: doc(API).shown, again: '' },
        ] }]])
        expect(sendButton(page).element.disabled).toBe(true)
        const before = server.ask.mock.calls.length
        await answers()
        expect(server.ask.mock.calls.length).toBeGreaterThan(before)
        expect(marked(page, RULES)).toBe('Undecided')
        expect(sessionStorage.getItem('reel.knowledge.p')).toBeNull()
    })

    it('keeps the marks a refusal leaves, and takes off the one on a changed document with the reason', async () => {
        const page = await show()
        await press(page, RULES, 'Accept')
        await press(page, API, 'Drop the link')
        await sendButton(page).trigger('click')
        change(RULES, { shown: 'another', text: 'another text\n' })
        await answers({ changed: RULES })
        expect(page.find('[role="alert"]').text()).toContain('Nothing was sent: ' + title(RULES) + ' was changed by somebody else.')
        expect(marked(page, RULES)).toBe('Read it again')
        expect(marked(page, API)).toBe('Drop')
        // The new text is opened from its beginning, and can be decided.
        expect(document.activeElement).toBe(page.find('.know-head h2').element)
        expect(page.find('.know-doc pre').element.textContent).toBe('another text\n')
        expect(button(page, 'Accept')).toBeDefined()

        await sendButton(page).trigger('click')
        await answers({ decisions: 'The decisions would break the knowledge: x.' })
        expect(page.find('[role="alert"]').text()).toContain('The decisions would break the knowledge: x.')
        expect(marked(page, API)).toBe('Drop')
    })

    it('leaves a person where they went while it was on its way', async () => {
        const page = await show()
        await press(page, RULES, 'Accept')
        await sendButton(page).trigger('click')
        await open(page, API)
        change(RULES, { shown: 'another', text: 'another text\n' })
        await answers({ changed: RULES })
        expect(page.find('.know-head h2').text()).toBe(title(API))
        expect(button(page, 'Open it')).toBeDefined()
    })

    it('names a document that waits no more and does not lead to it', async () => {
        const page = await show()
        await press(page, RULES, 'Accept')
        await press(page, API, 'Drop the link')
        await sendButton(page).trigger('click')
        const name = title(RULES)
        answer = { ...answer, docs: answer.docs.filter((d) => d.id !== RULES) }
        await answers({ changed: RULES })
        expect(page.find('[role="alert"]').text()).toBe(`Nothing was sent: ${name} waits for no decision any more. It was decided or removed on the main branch. Your other choices are kept.`)
        expect(page.text()).not.toContain('was taken off')
        expect(page.find('.know-doc').exists()).toBe(true)
        expect(marked(page, API)).toBe('Drop')
    })

    it('is off with nothing marked, while a set is under way and where the rules forbid it', async () => {
        const page = await show()
        expect(sendButton(page).element.disabled).toBe(true)
        expect(page.text()).toContain('Nothing is written until you send.')
        await press(page, RULES, 'Accept')
        expect(sendButton(page).element.disabled).toBe(false)
        expect(page.text()).toContain('One pull request, merged once checks pass.')
        page.unmount()

        answer = { ...answer, underWay: true, why: 'The last set of decisions is still under way.' }
        const waiting = await show()
        expect(sendButton(waiting).element.disabled).toBe(true)
        expect(waiting.text()).toContain('You can send more once Reel has sent the last decisions.')
        expect(button(waiting, 'Accept')).toBeDefined()
        waiting.unmount()

        answer = { ...answer, underWay: false, why: 'Git.flow is staging.' }
        const forbidden = await show()
        expect(sendButton(forbidden).element.disabled).toBe(true)
        expect(forbidden.find('.know-bar').text()).toContain('Git.flow is staging.')
        expect(button(forbidden, 'Accept')).toBeUndefined()
    })
})

describe('the marks', () => {
    it('are there again after the page reloads, but not one on a text that is another now', async () => {
        const first = await show()
        await press(first, RULES, 'Accept')
        await press(first, API, 'Keep the link')
        first.unmount()
        const again = await show()
        expect(marked(again, RULES)).toBe('Accept')
        expect(marked(again, API)).toBe('Keep')
        again.unmount()

        change(RULES, { shown: 'another' })
        const later = await show()
        expect(marked(later, RULES)).toBe('Read it again')
        expect(later.text()).toContain('Your choice on ' + title(RULES) + ' was taken off: it was changed.')
        expect(marked(later, API)).toBe('Keep')
    })

    it('are not taken for a document that came to stand in the place of the open one', async () => {
        const page = await show()
        await open(page, RULES)
        answer = { ...answer, docs: answer.docs.filter((d) => d.id !== RULES) }
        await page.setProps({ autopilot: { ...frame.autopilot, reach: 'commit' } })
        await flushPromises()
        const now = page.find('.know-head h2').text()
        expect(now).not.toBe('')
        expect(button(page, 'Accept')).toBeUndefined()
        expect(button(page, 'Reject')).toBeUndefined()
        expect(button(page, 'Decide again')).toBeUndefined()
        expect(page.find('.know-bar').text()).toContain('What you had open waits for no decision any more. This is another document.')
        await button(page, 'Read it')!.trigger('click')
        await flushPromises()
        expect(document.activeElement).toBe(page.find('.know-head h2').element)
        expect(page.find('.know-head h2').text()).toBe(now)
        expect(page.find('.know-bar').text()).not.toContain('This is another document.')
    })

    it('are asked for anew on a document that changed while it was open, though it had none', async () => {
        const page = await show()
        await open(page, RULES)
        expect(page.find('.know-doc').text()).not.toContain('It was changed since you opened it')
        change(RULES, { text: 'another text', shown: 'another' })
        await page.setProps({ autopilot: { ...frame.autopilot, reach: 'commit' } })
        await flushPromises()
        expect(marked(page, RULES)).toBe('Read it again')
        expect(page.find('.know-doc [role="status"]').text()).toBe('It was changed since you opened it. This is its text now: read it again.')
        // The bar is always in sight, and gives no verdict before the new text is gone to.
        expect(button(page, 'Accept')).toBeUndefined()
        expect(page.find('.know-bar').text()).toContain('The text was changed while it stood open.')
        await button(page, 'Read it again')!.trigger('click')
        await flushPromises()
        expect(document.activeElement).toBe(page.find('.know-head h2').element)
        await button(page, 'Accept')!.trigger('click')
        expect(page.find('.know-doc [role="status"]').exists()).toBe(false)
    })

    it('stay on a page that keeps its newer reading over an older one, and nothing is sent from it', async () => {
        const page = await show()
        await press(page, RULES, 'Accept')
        const fresh = answer
        answer = { ...fresh, stale: true, why: 'The forge was not reached.', docs: [doc(API, { shown: 'old' })] }
        server.connection.value = 'reconnecting'
        await nextTick()
        server.connection.value = 'live'
        await flushPromises()
        answer = fresh
        expect(page.findAll('.know-item').length).toBe(3)
        expect(marked(page, RULES)).toBe('Accept')
        expect(page.text()).toContain('GitHub did not answer')
        expect(sendButton(page).element.disabled).toBe(true)
    })

    it('are not offered on a first reading that is stale, and are not lost by it', async () => {
        const first = await show()
        await press(first, RULES, 'Accept')
        first.unmount()
        answer = { ...answer, stale: true, why: 'The forge was not reached.', docs: [doc(API)] }
        const page = await show()
        expect(page.text()).toContain('GitHub did not answer')
        expect(button(page, 'Keep the link')).toBeUndefined()
        expect(sendButton(page).element.disabled).toBe(true)
        expect(sessionStorage.getItem('reel.knowledge.p')).toContain('payments/RULES.md')
    })
})

describe('what is said of an earlier set under way', () => {
    it.each([
        ['sending', 'You can send more once Reel has sent the last decisions.'],
        ['waiting', 'You can send more once Reel has merged this pull request.'],
    ] as const)('in the state %s', async (state, said) => {
        const page = await show({ ...fixture().set, state, underWay: true })
        expect(page.find('.know-send').text()).toContain(said)
        expect(page.text()).not.toContain('to send more')
    })
})

describe('an origin of no forge Reel knows', () => {
    const why = 'Origin is no repository of the forge: sign in with: glab auth login --hostname git.other.test.'
    const unknown = () => ({ ...answer, stale: true, noForge: true, why })
    const said = (page: Page) => {
        const banner = page.find('.banner.quiet')
        expect(banner.text()).toContain('Reel works with GitHub and GitLab, and does not recognize origin as either.')
        expect(banner.text()).toContain('This is the main branch as this Mac has it. Without them, choose the level Commit in Settings: your decisions then stay in your repository. ' + why)
        expect(banner.find('a[href="/projects/p/settings"]').text()).toBe('Settings')
        expect(page.text()).not.toContain('did not answer')
        expect(button(page, 'Try again')).toBeUndefined()
        expect(page.find('.know-send').text()).toContain('Nothing can be sent now.')
        expect(sendButton(page).element.disabled).toBe(true)
    }

    it('is said in place of a silence, with the way out', async () => {
        answer = unknown()
        said(await show())
    })

    it('is not taken for a forge that falls silent', async () => {
        const page = await show()
        answer = unknown()
        server.connection.value = 'reconnecting'
        await nextTick()
        server.connection.value = 'live'
        await flushPromises()
        said(page)
    })
})

describe('the readings', () => {
    it('drop an answer that comes late', async () => {
        const held: ((read: Read) => void)[] = []
        server.ask.mockImplementation(() => new Promise<Read>((done) => held.push(done)))
        const page = await show()
        await page.setProps({ set: fixture().set })
        await flushPromises()
        expect(held.length).toBe(2)
        held[1]!({ ...answer, docs: [doc(API)] })
        await flushPromises()
        held[0]!(answer)
        await flushPromises()
        expect(page.findAll('.know-item').length).toBe(1)
    })

    it('are made again when a set gets further, the level moves, the connection comes back and the window gets the focus', async () => {
        vi.useFakeTimers({ toFake: ['Date'] })
        const page = await show({ ...fixture().set, state: 'waiting', underWay: true })
        expect(server.request!().only).toEqual(['runs', 'set'])
        const times = () => server.ask.mock.calls.length
        expect(times()).toBe(1)
        await page.setProps({ set: fixture().set })
        await flushPromises()
        expect(times()).toBe(2)
        await page.setProps({ autopilot: { ...frame.autopilot, reach: 'commit' } })
        await flushPromises()
        expect(times()).toBe(3)
        server.connection.value = 'reconnecting'
        await nextTick()
        server.connection.value = 'live'
        await flushPromises()
        expect(times()).toBe(4)
        window.dispatchEvent(new Event('focus'))
        expect(times()).toBe(4)
        vi.advanceTimersByTime(30_000)
        window.dispatchEvent(new Event('focus'))
        expect(times()).toBe(5)
    })
})

describe('an earlier set', () => {
    it('holds its documents until the person asks to decide one again', async () => {
        const page = await show(fixture().set)
        expect(marked(page, BASKET)).toBe('Accepted, not merged')
        await open(page, BASKET)
        expect(button(page, 'Accept')).toBeUndefined()
        expect(page.text()).toContain('At this level you merge it yourself.')
        expect(page.find('a[href="https://github.com/o/r/pull/7"]').exists()).toBe(true)
        await button(page, 'Decide again')!.trigger('click')
        await flushPromises()
        expect(document.activeElement).toBe(button(page, 'Accept')!.element)
        await button(page, 'Reject')!.trigger('click')
        await sendButton(page).trigger('click')
        expect(posted()[0]![1]).toEqual({ decisions: [{ id: BASKET, path: doc(BASKET).path, verdict: 'reject', shown: doc(BASKET).shown, again: doc(BASKET).held!.set }] })
    })

    it('hands the focus on in the bar when it was pressed there, for a narrow screen shows no other', async () => {
        const page = await show(fixture().set)
        await open(page, BASKET)
        await page.find('.know-bar .know-offer').trigger('click')
        await flushPromises()
        expect(document.activeElement).toBe(page.find('.know-bar .know-offer').element)
    })

    it('is passed over alone: a set made after it holds the document again', async () => {
        const page = await show(fixture().set)
        await open(page, BASKET)
        await button(page, 'Decide again')!.trigger('click')
        await button(page, 'Reject')!.trigger('click')
        change(BASKET, { held: { ...doc(BASKET).held!, set: 'newer' } })
        await page.setProps({ autopilot: { ...frame.autopilot, reach: 'commit' } })
        await flushPromises()
        expect(marked(page, BASKET)).toBe('Accepted, not merged')
        expect(page.text()).toContain('was taken off: an earlier set decided it')
    })

    it('that is under way leaves its documents no buttons, from the props before the next reading', async () => {
        free()
        const under: SentSet = { ...fixture().set, state: 'waiting', underWay: true, decisions: [{ id: RULES, path: doc(RULES).path, verdict: 'accept', shown: doc(RULES).shown }] }
        const page = await show(under)
        expect(marked(page, RULES)).toBe('Accepted, not merged')
        await open(page, RULES)
        expect(button(page, 'Accept')).toBeUndefined()
        expect(button(page, 'Decide again')).toBeUndefined()
        expect(page.find('.set-change').text()).toContain('1 decision is waiting to be merged')
    })

    it('links only a web address and gives the command of a kept branch', async () => {
        const kept: SentSet = { ...fixture().set, state: 'kept', url: 'javascript:alert(1)', command: 'git merge task/x' }
        change(BASKET, { held: { ...doc(BASKET).held!, url: 'javascript:alert(1)' } })
        const page = await show(kept)
        await open(page, BASKET)
        expect(document.querySelector('a[href^="javascript"]')).toBeNull()
        expect(page.find('.set-change').text()).toContain('git merge task/x')
    })

    it('stands above the list for a day after it was merged or failed', async () => {
        free()
        for (const [state, changedAt, there] of [['merged', '2026-12-24T09:00:00Z', true], ['failed', '2026-12-22T09:00:00Z', false], ['opened', '2026-12-24T09:00:00Z', false]] as const) {
            const page = await show({ ...fixture().set, state, changedAt })
            expect(page.find('.set-change').exists()).toBe(there)
            page.unmount()
        }
    })
})

describe('the states of the page', () => {
    it('says that it reads, that nothing waits, or why nothing could be read', async () => {
        server.ask.mockImplementation(() => new Promise(() => {}))
        const reading = await show()
        expect(reading.text()).toContain('Reading the main branch')
        expect(reading.findAll('.know-item').length).toBe(0)
        reading.unmount()

        server.ask.mockImplementation(async () => ({ ...answer, docs: [], holding: [] }))
        const empty = await show()
        expect(empty.text()).toContain('Nothing waits for your decision')
        empty.unmount()

        server.ask.mockImplementation(async () => ({ ...answer, error: 'The default branch cannot be had.', docs: [] }))
        const failed = await show()
        expect(failed.text()).toContain('The default branch cannot be had.')
        expect(failed.text()).not.toContain('Nothing waits')
        failed.unmount()

        server.ask.mockRejectedValueOnce(new Error('gone')).mockImplementation(async () => answer)
        const silent = await show()
        expect(silent.text()).toContain('Reel does not answer')
        await button(silent, 'Try again')!.trigger('click')
        await flushPromises()
        expect(silent.findAll('.know-item').length).toBe(3)
    })

    it('groups by domain, then the whole project, then the changed links', async () => {
        const page = await show()
        expect(page.findAll('.know-list h2').map((h) => h.text().replace(/\s+/g, ' '))).toEqual(['payments 1', 'Whole project 1', 'Linked files that changed 1'])
    })

    it('decides nothing by Enter, and keeps the focus with what is opened', async () => {
        const page = await show()
        await item(page, RULES).trigger('keydown', { key: 'Enter' })
        await open(page, RULES)
        const heading = page.find('.know-doc h2')
        expect(document.activeElement).toBe(heading.element)
        await heading.trigger('keydown', { key: 'Enter' })
        await heading.trigger('keydown', { key: '1' })
        expect(posted()).toEqual([])
        expect(marked(page, RULES)).toBe('Undecided')
        // A new reading moves no focus.
        const row1 = item(page, API).element as HTMLButtonElement
        row1.focus()
        server.connection.value = 'reconnecting'
        await nextTick()
        server.connection.value = 'live'
        await flushPromises()
        expect(document.activeElement).toBe(row1)
        await button(page, 'Back to the list')!.trigger('click')
        await flushPromises()
        expect(document.activeElement).toBe(item(page, RULES).element)
    })
})

describe('the way back to the list', () => {
    const sheets = import.meta.glob('../css/{base,knowledge}.css', { query: '?raw', import: 'default', eager: true }) as Record<string, string>

    it('stands on a narrow screen only, though the style of a button comes later', () => {
        const style = document.head.appendChild(document.createElement('style'))
        style.textContent = sheets['../css/knowledge.css'] + sheets['../css/base.css']
        document.body.innerHTML = '<div class="know"><button class="btn know-back">Back to the list</button></div>'
        expect(getComputedStyle(document.querySelector('button')!).display).toBe('none')
        style.remove()
    })
})
