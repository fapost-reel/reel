<script setup lang="ts">
import { ref } from 'vue'

/** A command for the terminal, with a button to copy it where the browser can. */
const props = defineProps<{ text: string }>()

const clipboard = typeof navigator !== 'undefined' ? navigator.clipboard : undefined
const copied = ref(false)

async function copy() {
    await clipboard!.writeText(props.text)
    copied.value = true
}
</script>

<template>
    <span class="cmd">
        <code>{{ text }}</code>
        <button v-if="clipboard" type="button" class="btn ghost small" @click="copy">{{ copied ? 'Copied' : 'Copy' }}</button>
    </span>
</template>
