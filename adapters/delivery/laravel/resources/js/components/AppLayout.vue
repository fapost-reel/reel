<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { provideForge } from '../forge'
import type { State } from '../live'
import type { Frame } from '../types'
import Rail from './Rail.vue'
import SideList from './SideList.vue'
import SwitchBar from './SwitchBar.vue'
import TopBar from './TopBar.vue'

/** The shell of a project's pages: the rail, the list and the page under its header. */
const props = defineProps<{ frame: Frame; connection: State; run?: string; task?: string; section?: 'runs' | 'conversations' | 'queue' | 'release' | 'specs' | 'knowledge' | 'settings' | 'machine' }>()
/** What waits in the runs, and beside them what agents proposed, which waits on the conversations' page. */
const counts = computed(() => {
    const runs = props.frame.runs.filter((r) => (r.status === 'waiting' && r.need !== 'paused') || r.asksMerge).length
    return { runs, conversations: Math.max(0, (props.frame.waitingCount ?? 0) - runs) }
})
provideForge(() => props.frame.forge)

// On a narrow screen the list stands behind a button.
const list = ref(false)
const opener = '[aria-controls="side-list"]'

// The open list covers the button that opened it, so the focus moves into the list.
async function toggle() {
    list.value = !list.value
    if (!list.value) return
    await nextTick()
    document.querySelector<HTMLElement>('#side-list .list-close')?.focus()
    // Hidden until now, the list could not scroll to the open run when it was made.
    document.querySelector('#side-list .runs [aria-current]')?.scrollIntoView?.({ block: 'nearest' })
}

// Closed by its button or by Escape, it gives the focus back to what opened it.
function close() {
    list.value = false
    document.querySelector<HTMLElement>(opener)?.focus()
}

function key(event: KeyboardEvent) {
    // Escape in a window over the list is the window's own, held down too.
    if (!list.value || event.key !== 'Escape' || event.repeat || document.querySelector('[role="dialog"]')) return
    close()
}

function press(event: Event) {
    if (!list.value || !(event.target instanceof Element)) return
    // The opener closes the list itself: closed here, the click that follows would open it again.
    if (!event.target.closest('#side-list, ' + opener)) list.value = false
}

onMounted(() => {
    window.addEventListener('keydown', key)
    document.addEventListener('pointerdown', press)
})
onBeforeUnmount(() => {
    window.removeEventListener('keydown', key)
    document.removeEventListener('pointerdown', press)
})
</script>

<template>
    <div class="shell" :class="{ stale: connection === 'reconnecting' || connection === 'restarted' }">
        <Rail :href="'/projects/' + frame.project.id" :section="section" :counts="counts" />
        <SideList id="side-list" :frame="frame" :current="run" :task="task" :class="{ open: list }" @close="close" />
        <main class="main">
            <TopBar :key="frame.project.id" :frame="frame" :connection="connection" :list="list" :machine="section === 'machine'" @list="toggle">
                <slot name="title" />
            </TopBar>
            <SwitchBar />
            <div class="content">
                <slot />
            </div>
            <slot name="dock" />
        </main>
    </div>
</template>
