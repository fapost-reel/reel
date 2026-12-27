<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { onBeforeUnmount, onMounted } from 'vue'
import BeingConnected from '../components/BeingConnected.vue'
import LineMark from '../components/LineMark.vue'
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
                <LineMark />
                <h1>No projects yet</h1>
                <p>Reel works on git repositories. Connect the folder of one.</p>
                <Link href="/connect" class="btn primary">Connect project</Link>
            </div>
            <BeingConnected />
        </main>
    </div>
</template>
