import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import AddProject from './components/AddProject.vue'

vi.mock('@inertiajs/vue3', () => ({ router: { post: vi.fn() } }))
enableAutoUnmount(afterEach)

interface Asked {
    path: string
    init: RequestInit
    answer: (body: { path: string; error: string }, status?: number) => Promise<void>
    fail: () => Promise<void>
}
let asked: Asked[]

beforeEach(() => {
    asked = []
    vi.mocked(router.post).mockReset()
    document.head.innerHTML = '<meta name="csrf-token" content="t0ken">'
    // The window of the daemon answers when the test says so.
    vi.stubGlobal('fetch', (path: string, init: RequestInit) =>
        new Promise((resolve, reject) => {
            init.signal?.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')))
            asked.push({
                path, init,
                answer: async (body, status = 200) => {
                    resolve({ ok: status === 200, status, json: async () => body })
                    await flushPromises()
                },
                fail: async () => {
                    reject(new TypeError('no answer'))
                    await flushPromises()
                },
            })
        }))
})
afterEach(() => vi.unstubAllGlobals())

function opened() {
    const page = mount(AddProject, { attachTo: document.body })
    const input = page.find('input')
    const choose = page.find('button[type="button"]')
    const add = page.find('button[type="submit"]')
    const value = () => (input.element as HTMLInputElement).value
    const alerts = () => page.findAll('[role="alert"]').map((p) => p.text())
    return { page, input, choose, add, value, alerts }
}

describe('choosing the folder of a project', () => {
    it('asks once while the window is open, and leaves the field usable', async () => {
        const { input, choose, add } = opened()
        expect(choose.text()).toBe('Choose…')
        await choose.trigger('click')
        await choose.trigger('click')
        expect(asked.length).toBe(1)
        expect(asked[0].path).toBe('/projects/folder')
        expect(asked[0].init.method).toBe('POST')
        expect(asked[0].init.body).toBeUndefined()
        expect(asked[0].init.credentials).toBe('same-origin')
        expect(asked[0].init.headers).toMatchObject({ 'X-CSRF-TOKEN': 't0ken', Accept: 'application/json' })
        expect(choose.text()).toBe('Choosing')
        expect(choose.attributes('disabled')).toBeDefined()
        expect(input.attributes('disabled')).toBeUndefined()
        await input.setValue('~/typed')
        expect(add.attributes('disabled')).toBeUndefined()
    })

    it('names the field by its label alone', () => {
        const { page, input } = opened()
        const label = page.find('label')
        expect(input.attributes('id')).toBeTruthy()
        expect(label.attributes('for')).toBe(input.attributes('id'))
        expect(label.text()).toBe('Folder of the repository')
    })

    it('puts the folder in the field and sends it exactly as it came', async () => {
        const { page, choose, value } = opened()
        const folder = '/x/a "b" п\ny\n/'
        await choose.trigger('click')
        await asked[0].answer({ path: folder, error: '' })
        expect(value()).toContain('/x/a "b"')
        expect(choose.text()).toBe('Choose…')
        await page.find('form').trigger('submit')
        expect(vi.mocked(router.post).mock.lastCall![1]).toEqual({ path: folder })
    })

    it('leaves the field and says nothing after a cancel', async () => {
        const { input, choose, value, alerts } = opened()
        await input.setValue('~/typed')
        await choose.trigger('click')
        await asked[0].answer({ path: '', error: '' })
        expect(value()).toBe('~/typed')
        expect(alerts()).toEqual([])
        expect(choose.attributes('disabled')).toBeUndefined()
    })

    it('says in place why there is no window, until it is pressed again', async () => {
        const { choose, alerts } = opened()
        await choose.trigger('click')
        await asked[0].answer({ path: '', error: 'The folder window cannot be opened. Type the path instead.' })
        expect(alerts()).toEqual(['The folder window cannot be opened. Type the path instead.'])
        await choose.trigger('click')
        expect(alerts()).toEqual([])
    })

    it('says what to do when the request fails', async () => {
        const { choose, value, alerts } = opened()
        await choose.trigger('click')
        await asked[0].answer({ path: '', error: '' }, 419)
        expect(alerts()[0]).toContain('Reload the page')
        await choose.trigger('click')
        await asked[1].fail()
        expect(alerts()[0]).toContain('Reel does not answer')
        expect(value()).toBe('')
        expect(choose.attributes('disabled')).toBeUndefined()
    })

    it('takes an old refusal away with a newly chosen folder', async () => {
        const { page, input, choose, alerts } = opened()
        await input.setValue('~/no')
        await page.find('form').trigger('submit')
        const options = vi.mocked(router.post).mock.lastCall![2]!
        options.onError!({ path: '~/no is not a folder.' })
        options.onFinish!({} as never)
        await flushPromises()
        await choose.trigger('click')
        await asked[0].answer({ path: '/x/app/', error: '' })
        expect(alerts()).toEqual([])
    })

    it('cannot be opened while the project is being added', async () => {
        const { page, input, choose } = opened()
        await input.setValue('~/app')
        await page.find('form').trigger('submit')
        expect(choose.attributes('disabled')).toBeDefined()
    })

    // The daemon closes its window when the request goes.
    it('ends the request when the form is left', async () => {
        const logged = vi.spyOn(console, 'error')
        const { page, choose } = opened()
        await choose.trigger('click')
        page.unmount()
        await flushPromises()
        expect(asked[0].init.signal!.aborted).toBe(true)
        expect(logged).not.toHaveBeenCalled()
    })

    // A browser keeps a page it left for the way back, with its request.
    it('ends the request when the browser goes to another address, and asks anew after the way back', async () => {
        const { choose, alerts } = opened()
        await choose.trigger('click')
        window.dispatchEvent(new Event('pagehide'))
        await flushPromises()
        expect(asked[0].init.signal!.aborted).toBe(true)
        expect(alerts()).toEqual([])
        await choose.trigger('click')
        expect(asked.length).toBe(2)
        expect(asked[1].init.signal!.aborted).toBe(false)
    })
})
