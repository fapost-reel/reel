import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { Terminal as Xterm } from '@xterm/xterm'
import { afterEach, describe, expect, it, vi } from 'vitest'
import AgentDialog from './components/AgentDialog.vue'
import Terminal from './components/Terminal.vue'
import { emptyDraft } from './draft'
import { useTerminal, type Ticket } from './terminal'
import { daemon, socket, Socket, until } from './testterminal'

vi.mock('@inertiajs/vue3', () => ({ router: { post: vi.fn() } }))
enableAutoUnmount(afterEach)
afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
})

const ticket = async (): Promise<Ticket> => ({ id: 't1', talk: 'dialog-one', error: '' })

async function connected(give = ticket) {
    daemon()
    const result = vi.fn()
    const terminal = useTerminal(give, result)
    await terminal.open()
    socket().accept()
    return { terminal, result }
}

describe('input', () => {
    const decode = (frames: (string | Uint8Array)[]) => frames.map((f) => new TextDecoder('utf-8', { fatal: true }).decode(f as Uint8Array))

    it('goes as UTF-8 in binary frames, Cyrillic included', async () => {
        const { terminal } = await connected()
        terminal.send('привет\r')
        expect(decode(socket().typed)).toEqual(['привет\r'])
    })

    it('of a big paste goes in frames of at most 16 KB, none cutting a character', async () => {
        const { terminal } = await connected()
        const paste = 'я'.repeat(9000) + '€'.repeat(9000) + '😀'.repeat(9000)
        terminal.send(paste)
        const frames = socket().typed as Uint8Array[]
        expect(Math.max(...frames.map((f) => f.byteLength))).toBeLessThanOrEqual(16 * 1024)
        expect(decode(frames).join('')).toBe(paste)
    })

    it('is dropped while there is no open socket', async () => {
        daemon()
        const terminal = useTerminal(ticket, vi.fn())
        terminal.send('a')
        await terminal.open()
        terminal.send('b')
        expect(socket().sent).toEqual([])
    })
})

describe('the size', () => {
    it('is told once the socket opens, kept within what the daemon takes', async () => {
        daemon()
        const terminal = useTerminal(ticket, vi.fn())
        terminal.resize(900, 0)
        await terminal.open()
        socket().accept()
        terminal.resize(NaN, 40)
        terminal.resize(100, 30)
        expect(socket().sent).toEqual(['{"cols":500,"rows":1}', '{"cols":100,"rows":30}'])
    })
})

describe('the states', () => {
    it('open a socket at the address of the ticket, and work once the agent started', async () => {
        const { terminal } = await connected()
        expect(socket().url).toBe('ws://' + location.host + '/terminals/t1')
        expect(socket().binaryType).toBe('arraybuffer')
        expect(terminal.state.value).toBe('opening')
        socket().tell({ type: 'started' })
        expect(terminal.state.value).toBe('working')
    })

    it.each([
        ['a close without "ended" is a broken connection', () => socket().drop(), 'lost', ''],
        ['"ended" with no reason is the agent\'s own end', () => socket().tell({ type: 'ended', why: '' }), 'ended', ''],
        ['"ended" with a reason before "started" never started', () => socket().tell({ type: 'ended', why: 'No token.' }), 'failed', 'No token.'],
    ])('%s', async (_, act, state, why) => {
        const { terminal } = await connected()
        act()
        expect([terminal.state.value, terminal.why.value]).toEqual([state, why])
    })

    it('say that an agent was broken off after it started', async () => {
        const { terminal } = await connected()
        socket().tell({ type: 'started' })
        socket().tell({ type: 'ended', why: 'Four hours passed.' })
        socket().drop()
        expect([terminal.state.value, terminal.why.value]).toEqual(['broken-off', 'Four hours passed.'])
        expect(socket().closed).toBe(true)
    })

    it.each([
        ['taken by another tab', { type: 'taken' }, 'taken', ''],
        ['let go of by the daemon', { type: 'detached', why: 'The agent does not take what is typed.' }, 'detached', 'The agent does not take what is typed.'],
    ])('say that a conversation which goes on was %s', async (_, frame, state, why) => {
        const { terminal } = await connected()
        socket().tell({ type: 'started' })
        socket().tell(frame)
        socket().drop()
        expect([terminal.state.value, terminal.why.value, socket().closed, terminal.busy()]).toEqual([state, why, true, false])
    })

    it('know the name of the conversation the ticket was for', async () => {
        daemon()
        const terminal = useTerminal(async () => ({ id: 't1', error: '', talk: 'dialog-a' }), vi.fn())
        await terminal.open()
        expect(terminal.talk.value).toBe('dialog-a')
    })

    it('fail with what the ticket was refused with', async () => {
        const { terminal } = await connected(ticket)
        terminal.close()
        daemon()
        const refused = useTerminal(async () => ({ id: '', error: 'Four terminals are open.' }), vi.fn())
        await refused.open()
        expect([refused.state.value, refused.why.value, Socket.all.length]).toEqual(['failed', 'Four terminals are open.', 0])
    })

    it.each([
        ['the answer of a refused request', new Error('Reel answered 500.'), 'Reel answered 500.'],
        ['no answer at all', new TypeError('Failed to fetch'), 'Reel does not answer.'],
    ])('fail with words for %s', async (_, thrown, why) => {
        daemon()
        const terminal = useTerminal(async () => Promise.reject(thrown), vi.fn())
        await terminal.open()
        expect([terminal.state.value, terminal.why.value]).toEqual(['failed', why])
    })

    it('open no socket when closed before the ticket came', async () => {
        daemon()
        let give = (_: Ticket) => {}
        let signal: AbortSignal | undefined
        const terminal = useTerminal((s) => {
            signal = s
            return new Promise((resolve) => (give = resolve))
        }, vi.fn())
        const opening = terminal.open()
        terminal.close()
        expect(signal!.aborted).toBe(true)
        give({ id: 't1', error: '' })
        await opening
        expect([terminal.state.value, Socket.all.length]).toEqual(['none', 0])
    })

    it.each(['opening', 'working', 'ended', 'failed', 'broken-off', 'lost'])('go to none when the person closes while %s', async (state) => {
        const { terminal } = await connected()
        if (state === 'working' || state === 'broken-off') socket().tell({ type: 'started' })
        if (state === 'ended') socket().tell({ type: 'ended', why: '' })
        if (state === 'failed' || state === 'broken-off') socket().tell({ type: 'ended', why: 'x' })
        if (state === 'lost') socket().drop()
        expect(terminal.state.value).toBe(state)
        terminal.close()
        expect([terminal.state.value, terminal.why.value, socket().closed || state === 'lost']).toEqual(['none', '', true])
    })

    it('are not changed by late frames of an old connection', async () => {
        const { terminal, result } = await connected()
        const old = socket()
        terminal.close()
        await terminal.open()
        old.tell({ type: 'started' })
        old.tell({ type: 'result', result: {} })
        old.tell({ type: 'ended', why: 'old' })
        old.drop()
        expect([terminal.state.value, terminal.why.value, result.mock.calls.length]).toEqual(['opening', '', 0])
    })

    it('keep output that came before the screen, in order', async () => {
        const { terminal } = await connected()
        socket().write('one ')
        const got: string[] = []
        terminal.read((bytes) => got.push(new TextDecoder().decode(bytes)))
        socket().write('two')
        expect(got.join('')).toBe('one two')
    })
})

/** The real xterm, as the component makes it, with a terminal connected to it. */
async function screen() {
    const { terminal } = await connected()
    const opened = vi.spyOn(Xterm.prototype, 'open')
    const page = mount(Terminal, { props: { terminal }, attachTo: document.body })
    await until(() => opened.mock.contexts.length > 0)
    const xterm = opened.mock.contexts[0] as Xterm
    const shown = async (text: string) => {
        socket().write(text)
        await new Promise<void>((done) => xterm.write('', done))
    }
    const line = (n: number) => xterm.buffer.active.getLine(n)!
    return { terminal, page, xterm, shown, line }
}

describe('what the agent writes', () => {
    it('makes no link of OSC 8', async () => {
        const { shown, line } = await screen()
        await shown('\x1b]8;;https://example.com\x07text\x1b]8;;\x07')
        expect(line(0).translateToString(true)).toBe('text')
        // xterm keeps the number of a cell's link there; without one there is nothing to press.
        const cell = line(0).getCell(0) as unknown as { extended: { urlId: number } }
        expect(cell.extended.urlId).toBeFalsy()
    })

    it('reaches no clipboard, window, question or markup', async () => {
        const clipboard = { writeText: vi.fn(), write: vi.fn(), readText: vi.fn(), read: vi.fn() }
        vi.spyOn(navigator, 'clipboard', 'get').mockReturnValue(clipboard as unknown as Clipboard)
        const open = vi.spyOn(window, 'open').mockReturnValue(null)
        const confirm = vi.fn(() => true)
        vi.stubGlobal('confirm', confirm)
        const title = document.title
        const { shown, line, page } = await screen()
        await shown('\x1b]52;c;aGVsbG8=\x07\x1b]0;taken\x07<img src=x onerror=alert(1)>')
        expect(line(0).translateToString(true)).toBe('<img src=x onerror=alert(1)>')
        expect(document.querySelectorAll('img')).toHaveLength(0)
        await until(() => !!page.element.parentElement!.querySelector('.xterm-rows')!.textContent!.includes('<img'))
        expect([open.mock.calls.length, confirm.mock.calls.length, document.title]).toEqual([0, 0, title])
        for (const call of Object.values(clipboard)) expect(call).not.toHaveBeenCalled()
    })

    it('is drawn with Cyrillic whole when a character is split between frames', async () => {
        const { line, xterm } = await screen()
        const bytes = new TextEncoder().encode('привет')
        socket().onmessage!({ data: bytes.slice(0, 3).buffer })
        socket().onmessage!({ data: bytes.slice(3).buffer })
        await new Promise<void>((done) => xterm.write('', done))
        expect(line(0).translateToString(true)).toBe('привет')
    })
})

describe('the screen', () => {
    it('tells its size to the daemon, at first and when it changes', async () => {
        const { xterm } = await screen()
        expect(socket().sent).toContain('{"cols":80,"rows":24}')
        xterm.resize(100, 30)
        expect(socket().sent.at(-1)).toBe('{"cols":100,"rows":30}')
    })
})

describe('the keyboard', () => {
    it('gives Tab and Escape to the agent and leaves by Control+Shift+M', async () => {
        const { xterm, page } = await screen()
        const press = (init: KeyboardEventInit) => xterm.textarea!.dispatchEvent(new KeyboardEvent('keydown', { bubbles: true, cancelable: true, ...init }))
        press({ key: 'Tab', code: 'Tab', keyCode: 9 })
        press({ key: 'Escape', code: 'Escape', keyCode: 27 })
        expect(socket().typed.map((b) => new TextDecoder().decode(b as Uint8Array))).toEqual(['\t', '\x1b'])
        expect(page.emitted('leave')).toBeUndefined()
        press({ key: 'М', code: 'KeyM', keyCode: 77, ctrlKey: true, shiftKey: true })
        expect(page.emitted('leave')).toHaveLength(1)
        expect(socket().typed).toHaveLength(2)
        expect(xterm.textarea!.getAttribute('aria-label')).toBe('Terminal of the agent')
    })

    it('has its keys back once there is no agent, so Tab moves on', async () => {
        const { xterm } = await screen()
        socket().tell({ type: 'ended', why: '' })
        const tab = new KeyboardEvent('keydown', { key: 'Tab', code: 'Tab', keyCode: 9, bubbles: true, cancelable: true })
        xterm.textarea!.dispatchEvent(tab)
        expect(tab.defaultPrevented).toBe(false)
    })
})

describe('leaving the page', () => {
    async function dialog() {
        daemon()
        const page = mount(AgentDialog, { props: { project: 'p', draft: emptyDraft(), unavailable: '' }, attachTo: document.body })
        await page.find('button').trigger('click')
        await flushPromises()
        socket().accept()
        return page
    }

    it('closes the channel on pagehide, and says so on the way back', async () => {
        const page = await dialog()
        window.dispatchEvent(new Event('pagehide'))
        await flushPromises()
        expect(socket().closed).toBe(true)
        expect(page.text()).toContain('The connection broke, so Reel stopped the agent.')
    })

    it('closes the channel on unmount', async () => {
        const page = await dialog()
        page.unmount()
        expect(socket().closed).toBe(true)
    })

    it('is asked about only while an agent works', async () => {
        const asks = () => {
            const event = new Event('beforeunload', { cancelable: true })
            window.dispatchEvent(event)
            return event.defaultPrevented
        }
        const page = await dialog()
        socket().tell({ type: 'started' })
        expect(asks()).toBe(true)
        socket().tell({ type: 'ended', why: '' })
        expect(asks()).toBe(false)
        page.unmount()
    })
})

describe('an image pasted or dropped into the terminal', () => {
    /** The page of a working terminal, with a daemon that answers a paste with what is given. */
    async function working(answer: { status?: number; path?: string; error?: string } = { path: '/state/tmp/paste-1.png' }) {
        const made = await screen()
        const posted: { path: string; init: RequestInit }[] = []
        vi.stubGlobal('fetch', async (path: string, init: RequestInit) => {
            posted.push({ path, init })
            const status = answer.status ?? 200
            return { ok: status < 300, status, json: async () => answer }
        })
        const typed = vi.spyOn(made.xterm, 'paste')
        socket().tell({ type: 'started' })
        await flushPromises()
        const box = made.page.element.querySelector('.terminal-box')!
        return { ...made, box, posted, typed }
    }

    const png = () => new File(['\x89PNG'], 'shot.png', { type: 'image/png' })

    /** What a browser hands a listener of a paste or a drop. */
    function fire(box: Element, type: 'paste' | 'drop', files: File[], text = '') {
        const event = new Event(type, { bubbles: true, cancelable: true })
        const data = { files, items: [], types: files.length ? ['Files'] : ['text/plain'], getData: () => text }
        Object.defineProperty(event, type === 'paste' ? 'clipboardData' : 'dataTransfer', { value: data })
        box.querySelector('textarea')!.dispatchEvent(event)
        return event
    }

    it.each(['paste', 'drop'] as const)('on %s goes to the daemon and its path is typed as a paste', async (type) => {
        const meta = document.head.appendChild(Object.assign(document.createElement('meta'), { name: 'csrf-token', content: 'tok' }))
        const { box, posted, typed } = await working()
        const file = png()
        const event = fire(box, type, [file])
        await flushPromises()
        expect(event.defaultPrevented).toBe(true)
        expect(posted.map((p) => p.path)).toEqual(['/terminal/dialog-one/paste'])
        expect(posted[0].init.body).toBe(file)
        expect(posted[0].init.method).toBe('POST')
        expect((posted[0].init.headers as Record<string, string>)['X-CSRF-TOKEN']).toBe('tok')
        expect(typed.mock.calls).toEqual([['/state/tmp/paste-1.png']])
        meta.remove()
    })

    it.each([
        ['a refusal of the daemon', { error: 'Only png, jpeg, gif and webp images can be pasted.' }, 'Only png, jpeg, gif and webp images can be pasted.'],
        ['an image over the limit', { status: 413 }, 'The image is larger than 10 MB.'],
        ['a failed request', { status: 500 }, 'Reel answered 500.'],
    ])('types nothing on %s and says why', async (_, answer, why) => {
        const { box, typed, page } = await working(answer)
        fire(box, 'paste', [png()])
        await flushPromises()
        expect(typed).not.toHaveBeenCalled()
        expect(socket().typed).toEqual([])
        expect(page.text()).toContain(why)
    })

    it('of a type that is not taken is not sent', async () => {
        const { box, typed, posted, page } = await working()
        fire(box, 'paste', [new File(['<svg/>'], 'a.svg', { type: 'image/svg+xml' })])
        await flushPromises()
        expect([posted.length, typed.mock.calls.length]).toEqual([0, 0])
        expect(page.text()).toContain('Only png, jpeg, gif and webp images can be pasted.')
    })

    it('leaves a paste of text to the terminal', async () => {
        const { box, posted } = await working()
        fire(box, 'paste', [], 'words')
        await flushPromises()
        expect(posted).toEqual([])
    })

    it('is not sent once the agent has ended', async () => {
        const { box, posted } = await working()
        socket().tell({ type: 'ended', why: '' })
        await flushPromises()
        fire(box, 'paste', [png()])
        await flushPromises()
        expect(posted).toEqual([])
    })
})

/** The screen of a conversation started in the short view, or in the detailed one, with its agent at work. */
async function viewed(short: boolean) {
    const { terminal } = await connected(async () => ({ id: 't1', talk: 'dialog-one', error: '', short }))
    socket().tell({ type: 'started' })
    const opened = vi.spyOn(Xterm.prototype, 'open')
    const page = mount(Terminal, { props: { terminal }, attachTo: document.body })
    await until(() => opened.mock.contexts.length > 0)
    const xterm = opened.mock.contexts[0] as Xterm
    const shown = async (text: string) => {
        socket().write(text)
        await new Promise<void>((done) => xterm.write('', done))
    }
    const inner = page.element.parentElement!.querySelector('.xterm-screen')!
    const typed = () => socket().typed.map((b) => new TextDecoder().decode(b as Uint8Array))
    const wheel = (deltaY: number, deltaMode = 0) => {
        const event = new WheelEvent('wheel', { deltaY, deltaMode, bubbles: true, cancelable: true })
        inner.dispatchEvent(event)
        return event
    }
    /** What a copy, by the keys or the menu, would put into the clipboard. */
    const copied = () => {
        const given: string[] = []
        const event = new Event('copy', { bubbles: true, cancelable: true })
        Object.defineProperty(event, 'clipboardData', { value: { setData: (_: string, text: string) => given.push(text) } })
        xterm.textarea!.dispatchEvent(event)
        return given
    }
    return { terminal, page, xterm, shown, inner, typed, wheel, copied }
}

const up = '\x1b[<64;1;1M'
const down = '\x1b[<65;1;1M'
const mouse = '\x1b[?1000h\x1b[?1002h\x1b[?1003h\x1b[?1006h'

describe('the short view', () => {
    it('lets no OSC 52 reach a clipboard', async () => {
        const clipboard = { writeText: vi.fn(), write: vi.fn(), readText: vi.fn(), read: vi.fn() }
        vi.spyOn(navigator, 'clipboard', 'get').mockReturnValue(clipboard as unknown as Clipboard)
        const { shown, copied } = await viewed(true)
        await shown('\x1b]52;c;aGVsbG8=\x07')
        expect(copied()).toEqual([])
        for (const call of Object.values(clipboard)) expect(call).not.toHaveBeenCalled()
    })

    it('keeps the mouse for selecting: the modes the agent asks for stay off', async () => {
        const { shown, xterm } = await viewed(true)
        await shown(mouse + '\x1b[?9h\x1b[?1000;1006h\x1b[?1005;1015;1016h')
        expect(xterm.modes.mouseTrackingMode).toBe('none')
        // One sequence with another mode in it is applied whole.
        await shown('\x1b[?1000;2004h')
        expect([xterm.modes.mouseTrackingMode, xterm.modes.bracketedPasteMode]).toEqual(['vt200', true])
    })

    it('holds as much when the ticket answers after the screen is there', async () => {
        daemon()
        let give!: (ticket: Ticket) => void
        const terminal = useTerminal(() => new Promise((resolve) => (give = resolve)), vi.fn())
        const opening = terminal.open()
        const opened = vi.spyOn(Xterm.prototype, 'open')
        mount(Terminal, { props: { terminal }, attachTo: document.body })
        await until(() => opened.mock.contexts.length > 0)
        const xterm = opened.mock.contexts[0] as Xterm
        expect(terminal.short.value).toBeUndefined()
        give({ id: 't1', error: '', short: true })
        await opening
        socket().accept()
        socket().write(mouse)
        await new Promise<void>((done) => xterm.write('', done))
        expect([terminal.short.value, xterm.modes.mouseTrackingMode]).toEqual([true, 'none'])
    })

    it.each([
        ['the normal buffer, which a cut replay may leave', ''],
        ['the whole screen', '\x1b[?1049h'],
    ])('gives the wheel to the agent line by line, in %s', async (_, buffer) => {
        const { shown, wheel, typed, inner } = await viewed(true)
        await shown(buffer)
        // xterm scrolls its own lines there and lets nothing further.
        inner.addEventListener('wheel', (event: Event) => event.stopPropagation())
        expect(wheel(-3, 1).defaultPrevented).toBe(true)
        expect(typed()).toEqual([up, up, up])
        socket().sent.length = 0
        // Parts of a line are saved up.
        for (const pixels of [10, 10, 14]) wheel(pixels)
        expect(typed()).toEqual([down, down])
        socket().sent.length = 0
        wheel(1000, 1)
        expect(typed()).toHaveLength(20)
        socket().sent.length = 0
        wheel(-1, 1)
        expect(typed()).toEqual([up])
    })

    it('counts a page as the rows of the screen', async () => {
        const { wheel, typed, xterm } = await viewed(true)
        xterm.resize(80, 5)
        socket().sent.length = 0
        wheel(1, 2)
        expect(typed()).toEqual(Array(5).fill(down))
    })

    it('leaves the wheel to the page once the agent has ended', async () => {
        const { wheel, typed } = await viewed(true)
        socket().tell({ type: 'ended', why: '' })
        expect(wheel(-3, 1).defaultPrevented).toBe(false)
        expect(typed()).toEqual([])
    })

    it('copies a selection whose text stands', async () => {
        const { shown, xterm, copied } = await viewed(true)
        await shown('hello')
        xterm.select(0, 0, 5)
        await shown('\r\nmore')
        expect(xterm.getSelection()).toBe('hello')
        expect(copied()).toEqual(['hello'])
    })

    it('drops a selection once other text stands under it', async () => {
        const { shown, xterm, copied } = await viewed(true)
        await shown('hello')
        xterm.select(0, 0, 5)
        await shown('\rrm -f')
        expect(xterm.hasSelection()).toBe(false)
        expect(copied()).toEqual([])
    })

    it('copies nothing foreign before the drop', async () => {
        const { shown, xterm, copied } = await viewed(true)
        await shown('hello')
        xterm.select(0, 0, 5)
        let given: string[] | undefined
        // Called when the text is in the cells and nothing has yet been told of it.
        await new Promise<void>((done) => xterm.write('\rrm -f', () => ((given = copied()), done())))
        expect([given, xterm.hasSelection()]).toEqual([[], false])
    })

    it('drops the selection when the wheel turns', async () => {
        const { shown, xterm, wheel } = await viewed(true)
        await shown('hello')
        xterm.select(0, 0, 5)
        wheel(-1, 1)
        expect(xterm.hasSelection()).toBe(false)
    })

    it('takes the text as it is when the mouse is let go, not while it is held', async () => {
        const { shown, xterm, inner, copied } = await viewed(true)
        await shown('hello')
        inner.dispatchEvent(new MouseEvent('mousedown', { button: 0, bubbles: true, cancelable: true }))
        xterm.select(0, 0, 5)
        await shown('\rworld')
        expect(xterm.hasSelection()).toBe(true)
        document.dispatchEvent(new MouseEvent('mouseup', { button: 0, bubbles: true }))
        expect(copied()).toEqual(['world'])
        await shown('\rother')
        expect(xterm.hasSelection()).toBe(false)
    })

    it('ends the hold at the menu of a press, which may swallow the release', async () => {
        const { shown, xterm, inner, copied } = await viewed(true)
        await shown('hello')
        inner.dispatchEvent(new MouseEvent('mousedown', { button: 0, ctrlKey: true, bubbles: true, cancelable: true }))
        xterm.select(0, 0, 5)
        inner.dispatchEvent(new MouseEvent('contextmenu', { button: 0, ctrlKey: true, bubbles: true, cancelable: true }))
        await shown('\rworld')
        document.dispatchEvent(new MouseEvent('mouseup', { button: 2, bubbles: true }))
        expect([xterm.hasSelection(), copied()]).toEqual([false, []])
    })

    it('takes no release of another button for the one that selects', async () => {
        const { shown, xterm, inner, copied } = await viewed(true)
        await shown('hello')
        inner.dispatchEvent(new MouseEvent('mousedown', { button: 0, bubbles: true, cancelable: true }))
        xterm.select(0, 0, 5)
        await shown('\rworld')
        document.dispatchEvent(new MouseEvent('mouseup', { button: 2, bubbles: true }))
        expect(copied()).toEqual([])
    })
})

describe('the detailed view', () => {
    it('gives the agent the mouse when it asks, as before', async () => {
        const { shown, xterm } = await viewed(false)
        await shown(mouse)
        expect(xterm.modes.mouseTrackingMode).toBe('any')
    })

    it('leaves the wheel to xterm', async () => {
        const { wheel, typed, inner } = await viewed(false)
        const reached = vi.fn()
        inner.addEventListener('wheel', reached)
        wheel(-3, 1)
        expect(reached).toHaveBeenCalled()
        expect(typed().filter((sent) => sent.startsWith('\x1b[<'))).toEqual([])
    })

    it('keeps a selection over other text, as before', async () => {
        const { shown, xterm, copied } = await viewed(false)
        await shown('hello')
        xterm.select(0, 0, 5)
        await shown('\rworld')
        expect(copied()).toEqual(['world'])
    })
})
