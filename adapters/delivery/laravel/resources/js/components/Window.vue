<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref } from 'vue'

/** A window over the page, closed by Escape or its button. One to read in is wide; that one and a question shade the page, and a press on the shade closes it. */
defineProps<{ title: string; wide?: boolean; shade?: boolean }>()
const emit = defineEmits<{ close: [] }>()

const box = ref<HTMLElement>()
function key(event: KeyboardEvent) {
    if (event.key === 'Escape') emit('close')
}
// Kept, to give the focus back to what opened the window.
const before = document.activeElement
onMounted(async () => {
    window.addEventListener('keydown', key)
    await nextTick()
    ;(box.value?.querySelector<HTMLElement>('input') ?? box.value)?.focus()
})
onBeforeUnmount(() => {
    window.removeEventListener('keydown', key)
    if (before instanceof HTMLElement) before.focus()
})
</script>

<template>
    <div v-if="wide || shade" class="window-shade" @click="emit('close')" />
    <div class="window" :class="{ wide, shaded: shade }" role="dialog" :aria-label="title" tabindex="-1" ref="box">
        <header class="window-head">
            <h2>{{ title }}</h2>
            <button type="button" class="btn ghost small" @click="$emit('close')">Close</button>
        </header>
        <slot />
    </div>
</template>
