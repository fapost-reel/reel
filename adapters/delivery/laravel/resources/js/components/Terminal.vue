<script setup lang="ts">
import type { ITheme } from '@xterm/xterm'
import { onBeforeUnmount, onMounted, ref, useId, watch } from 'vue'
import { theme as chosenTheme } from '../theme'
import type { useTerminal } from '../terminal'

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
    <p v-if="terminal.refused.value" class="terminal-refused tone-fail" role="alert">{{ terminal.refused.value }}</p>
    <div class="terminal-frame">
        <div ref="box" class="terminal-box"></div>
    </div>
    <p v-show="terminal.busy()" :id="hint" class="c3">Tab and Escape go to the agent. Control+Shift+M leaves the terminal.</p>
</template>
