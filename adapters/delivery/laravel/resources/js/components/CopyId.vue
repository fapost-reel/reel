<script setup lang="ts">
import { nextTick, onBeforeUnmount, ref, useTemplateRef } from 'vue'
import Icon from './Icon.vue'

/** A button that copies a task's id. It stands beside the id, never inside another button. */
const props = defineProps<{ id: string }>()

const state = ref<'' | 'copied' | 'refused'>('')
const button = useTemplateRef<HTMLButtonElement>('button')
const note = useTemplateRef<HTMLElement>('note')
const held = useTemplateRef<HTMLElement>('held')
let presses = 0
let timer: ReturnType<typeof setTimeout> | undefined

/** Counts the answer still awaited out and takes the words away. */
function clear() {
    presses++
    clearTimeout(timer)
    state.value = ''
}
onBeforeUnmount(clear)

async function copy() {
    clear()
    const press = presses
    let copied = true
    try {
        // Without a clipboard this throws, as a refusal does.
        await navigator.clipboard.writeText(props.id)
    } catch {
        copied = false
    }
    if (press !== presses) return
    state.value = copied ? 'copied' : 'refused'
    if (copied) timer = setTimeout(clear, 2000)
    await nextTick()
    if (!note.value) return
    // The words lie over the page: near its right edge they move left to stay on it.
    const over = note.value.getBoundingClientRect().right - (document.documentElement.clientWidth - 8)
    if (over > 0) note.value.style.translate = -over + 'px'
    if (!held.value) return
    // Safari gives a pressed button no focus, and without it neither Escape nor leaving would be heard.
    button.value!.focus()
    const range = document.createRange()
    range.selectNodeContents(held.value)
    const selection = window.getSelection()!
    selection.removeAllRanges()
    selection.addRange(range)
}

function escape(event: KeyboardEvent) {
    if (state.value !== 'refused') return
    // The page's own Escape, which shuts the list, waits for the next one.
    event.stopPropagation()
    clear()
    button.value!.focus()
}

function left(event: FocusEvent) {
    const within = event.currentTarget as HTMLElement
    if (state.value === 'refused' && !within.contains(event.relatedTarget as Node | null)) clear()
}
</script>

<template>
    <span class="copy-id" @keydown.escape="escape" @focusout="left">
        <button ref="button" type="button" class="btn ghost small" :aria-label="'Copy the id ' + id" title="Copy the id" @click="copy">
            <Icon :name="state === 'copied' ? 'check' : 'copy'" />
        </button>
        <span role="status">
            <span v-if="state === 'copied'" ref="note" class="copy-note" title="">Copied</span>
            <span v-else-if="state === 'refused'" ref="note" class="copy-note" title="" tabindex="-1">The browser did not let Reel copy. The id is selected: press ⌘C. <code ref="held">{{ id }}</code></span>
        </span>
    </span>
</template>
