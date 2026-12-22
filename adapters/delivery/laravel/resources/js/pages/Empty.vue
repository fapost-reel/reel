<script setup lang="ts">
import { onBeforeUnmount, onMounted } from 'vue'
import Command from '../components/Command.vue'
import Rail from '../components/Rail.vue'
import { reload } from '../socket'

// There is no project, so no channel to listen on: the page asks until the first one is there.
// The request then leads to its page.
const every = 3000
let next: ReturnType<typeof setTimeout>
let left = false

function ask() {
    next = setTimeout(async () => {
        await reload(['projects'])
        if (!left) ask()
    }, every)
}
onMounted(ask)
onBeforeUnmount(() => {
    left = true
    clearTimeout(next)
})
</script>

<template>
    <div class="shell">
        <Rail />
        <main class="main">
            <div class="empty">
                <h1>No projects yet</h1>
                <p>Reel works on projects you add. Run this in the terminal, the page updates by itself.</p>
                <Command text="reel project add <path>" />
            </div>
        </main>
    </div>
</template>
