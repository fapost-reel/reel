<script setup lang="ts">
import type { ITheme } from '@xterm/xterm'
import { onBeforeUnmount, onMounted, ref, useId } from 'vue'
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
    term.textarea?.setAttribute('aria-label', 'Terminal of the agent')
    term.textarea?.setAttribute('aria-describedby', hint)
    fit.fit()
    props.terminal.resize(term.cols, term.rows)
    if (typeof ResizeObserver === 'function') {
        const watcher = new ResizeObserver(() => fit.fit())
        watcher.observe(box.value)
        undo.push(() => watcher.disconnect())
    }
    const scheme = window.matchMedia('(prefers-color-scheme: dark)')
    const recolour = () => (term.options.theme = theme())
    scheme.addEventListener('change', recolour)
    undo.push(() => scheme.removeEventListener('change', recolour))
    undo.push(props.terminal.read((bytes) => term.write(bytes)))
    // Not out of a field the person went on typing in while the agent started.
    const at = document.activeElement
    if (at === document.body || box.value.closest('.agent-dialog, .conversation')?.contains(at)) term.focus()
}

onMounted(() => show().catch(() => !gone && props.terminal.fail('The terminal could not be loaded. Reload the page.')))
onBeforeUnmount(() => {
    gone = true
    undo.reverse().forEach((step) => step())
})
</script>

<template>
    <div class="terminal-frame">
        <div ref="box" class="terminal-box"></div>
    </div>
    <p v-show="terminal.busy()" :id="hint" class="c3">Tab and Escape go to the agent. Control+Shift+M leaves the terminal.</p>
</template>
