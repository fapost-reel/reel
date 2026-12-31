<script setup lang="ts">
import type { ITheme, Terminal } from '@xterm/xterm'
import { onBeforeUnmount, onMounted, ref, useId, watch } from 'vue'
import { theme as chosenTheme } from '../theme'
import type { useTerminal } from '../terminal'
import ViewSwitch from './ViewSwitch.vue'

/**
 * The screen of an agent's terminal, drawn by xterm. What the agent writes is untrusted: it is drawn
 * as text, and nothing in it may open a link, reach the clipboard or name the window.
 */
const props = defineProps<{ terminal: ReturnType<typeof useTerminal> }>()
const emit = defineEmits<{ leave: [] }>()

const hint = useId()
const box = ref<HTMLElement>()
const undo: (() => void)[] = []
let gone = false

const token = (name: string) => getComputedStyle(document.documentElement).getPropertyValue(name).trim()
function theme(): ITheme {
    const ink = token('--termink') || undefined
    return { background: token('--term') || undefined, foreground: ink, cursor: ink }
}

/** The images a paste or a drop holds, none for one that is text with a picture of it. */
function images(data: DataTransfer | null): File[] {
    const files = Array.from(data?.files ?? []).filter((file) => file.type.startsWith('image/'))
    const text = data?.getData('text/plain') ?? ''
    // A file copied in the Finder comes with its name as text.
    return text && !files.some((file) => file.name === text) ? [] : files
}

// Before xterm's own listener, which takes the text of a paste alone: its textarea lies inside.
function take(data: DataTransfer | null, event: Event, term: { paste(data: string): void }) {
    const files = images(data)
    if (!files.length) return
    event.preventDefault()
    event.stopPropagation()
    for (const file of files) props.terminal.paste(file, (path) => term.paste(path))
}

// The mouse modes of DEC: 9 and the 1000s, which the short view asks for.
const mouseModes = new Set([9, 1000, 1002, 1003, 1005, 1006, 1015, 1016])

/**
 * The short view draws the whole screen and asks for the mouse. The page keeps the mouse, so that
 * xterm selects text as ever, and hands on the wheel alone. The clipboard stays the person's: they
 * copy, and only what they selected.
 */
function keepMouse(term: Terminal, box: HTMLElement) {
    // A sequence with another mode in it passes whole: it costs the selection, never more.
    const mouse = (params: (number | number[])[]) => params.every((p) => typeof p === 'number' && mouseModes.has(p))
    const modes = ['h', 'l'].map((final) => term.parser.registerCsiHandler({ prefix: '?', final }, mouse))

    // The part of a line the wheel has turned and the agent was not yet told.
    let turned = 0
    // Ahead of xterm, which scrolls lines of its own, where it has any, and lets nothing further.
    const wheel = (event: WheelEvent) => {
        if (!props.terminal.busy() || !event.deltaY) return
        event.preventDefault()
        event.stopPropagation()
        turned += event.deltaY * (event.deltaMode === 1 ? 1 : event.deltaMode === 2 ? term.rows : 1 / 17)
        const lines = Math.trunc(turned)
        turned -= lines
        // A wheel button of SGR, at the first cell.
        for (let n = Math.min(Math.abs(lines), 20); n > 0; n--) props.terminal.send(`\x1b[<${lines < 0 ? 64 : 65};1;1M`)
        term.clearSelection()
    }

    // xterm remembers the cells of a selection and reads them when it is copied, by which time the
    // agent may have drawn other words there. So the words are remembered, when they are selected.
    let words = ''
    let held = false
    const remember = () => (words = term.getSelection())
    const changed = () => term.hasSelection() && term.getSelection() !== words
    // While the button is down xterm tells of nothing, and the person still sees what they take.
    const pressed = (event: MouseEvent) => event.button === 0 && (held = true)
    const released = (event: MouseEvent) => {
        if (!held || event.button !== 0) return
        held = false
        remember()
    }
    // The menu may swallow the release, and xterm has selected the word under the pointer by now.
    const menu = () => {
        held = false
        remember()
    }
    const copy = (event: Event) => {
        if (!changed()) return
        term.clearSelection()
        event.preventDefault()
        event.stopPropagation()
    }
    const selected = term.onSelectionChange(remember)
    const written = term.onWriteParsed(() => !held && changed() && term.clearSelection())

    box.addEventListener('wheel', wheel, { capture: true, passive: false })
    box.addEventListener('mousedown', pressed, true)
    document.addEventListener('mouseup', released, true)
    box.addEventListener('contextmenu', menu)
    box.addEventListener('copy', copy, true)
    return () => {
        for (const handler of [...modes, selected, written]) handler.dispose()
        box.removeEventListener('wheel', wheel, true)
        box.removeEventListener('mousedown', pressed, true)
        document.removeEventListener('mouseup', released, true)
        box.removeEventListener('contextmenu', menu)
        box.removeEventListener('copy', copy, true)
    }
}

async function show() {
    // Loaded here, so that the other pages do not pay for it.
    const [{ Terminal }, { FitAddon }] = await Promise.all([
        import('@xterm/xterm'),
        import('@xterm/addon-fit'),
        import('@xterm/xterm/css/xterm.css'),
    ])
    const font = token('--font-mono') || 'monospace'
    // Measured before its font has come, every cell would be of another width.
    await document.fonts?.load?.('12.5px ' + font).catch(() => {})
    if (gone || !box.value) return

    const term = new Terminal({
        fontFamily: font,
        fontSize: 12.5,
        theme: theme(),
        linkHandler: { activate() {} },
    })
    undo.push(() => term.dispose())
    // A link (OSC 8) and the clipboard (OSC 52) are swallowed here; the handler of links does
    // nothing should one get through all the same.
    for (const osc of [8, 52]) term.parser.registerOscHandler(osc, () => true)
    term.attachCustomKeyEventHandler((event) => {
        // With no agent the keys are the page's again, and Tab goes on.
        if (!props.terminal.busy()) return false
        // Tab and Escape are the agent's, so leaving takes a chord of its own.
        if (event.type !== 'keydown' || !event.ctrlKey || !event.shiftKey || event.code !== 'KeyM') return true
        event.preventDefault()
        emit('leave')
        return false
    })
    term.onData((data) => props.terminal.send(data))
    term.onBinary((data) => props.terminal.send(Uint8Array.from(data, (c) => c.charCodeAt(0))))
    term.onResize(({ cols, rows }) => props.terminal.resize(cols, rows))

    const fit = new FitAddon()
    term.loadAddon(fit)
    term.open(box.value)
    const screen = box.value
    const pasted = (event: ClipboardEvent) => take(event.clipboardData, event, term)
    // Without both, a browser opens a file that is dropped in place of the page.
    const over = (event: DragEvent) => event.dataTransfer?.types.includes('Files') && event.preventDefault()
    const dropped = (event: DragEvent) => {
        if (event.dataTransfer?.types.includes('Files')) event.preventDefault()
        take(event.dataTransfer, event, term)
    }
    screen.addEventListener('paste', pasted, true)
    screen.addEventListener('dragover', over, true)
    screen.addEventListener('drop', dropped, true)
    undo.push(() => {
        screen.removeEventListener('paste', pasted, true)
        screen.removeEventListener('dragover', over, true)
        screen.removeEventListener('drop', dropped, true)
    })
    term.textarea?.setAttribute('aria-label', 'Terminal of the agent')
    term.textarea?.setAttribute('aria-describedby', hint)
    fit.fit()
    props.terminal.resize(term.cols, term.rows)
    if (typeof ResizeObserver === 'function') {
        const watcher = new ResizeObserver(([entry]) => {
            // In a tab that is not shown it has no size, and the agent would draw for a tiny screen.
            if (entry.contentRect.width) fit.fit()
        })
        watcher.observe(box.value)
        undo.push(() => watcher.disconnect())
    }
    const scheme = window.matchMedia('(prefers-color-scheme: dark)')
    const recolour = () => (term.options.theme = theme())
    scheme.addEventListener('change', recolour)
    undo.push(() => scheme.removeEventListener('change', recolour))
    undo.push(watch(chosenTheme, recolour))
    // The ticket may answer after the screen is there. It says the view before the first byte comes.
    const keep = (short?: boolean) => short && undo.push(keepMouse(term, screen))
    undo.push(watch(props.terminal.short, keep, { immediate: true, flush: 'sync' }))
    undo.push(props.terminal.read((bytes) => term.write(bytes)))
    // Not out of a field the person went on typing in while the agent started.
    const at = document.activeElement
    if (at === document.body || box.value.closest('.agent-dialog, .conversation, .talks-main')?.contains(at)) term.focus()
}

onMounted(() => show().catch(() => !gone && props.terminal.fail('The terminal could not be loaded. Reload the page.')))
onBeforeUnmount(() => {
    gone = true
    undo.reverse().forEach((step) => step())
})
</script>

<template>
    <ViewSwitch :shown="terminal.short.value" />
    <p v-if="terminal.refused.value" class="terminal-refused tone-fail" role="alert">{{ terminal.refused.value }}</p>
    <div class="terminal-frame">
        <div ref="box" class="terminal-box"></div>
    </div>
    <p v-show="terminal.busy()" :id="hint" class="c3">Tab and Escape go to the agent. Control+Shift+M leaves the terminal.</p>
</template>
