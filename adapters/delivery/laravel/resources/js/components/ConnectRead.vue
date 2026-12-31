<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { tell } from '../actions'
import { useTerminal, type Ticket } from '../terminal'
import { short } from '../view'
import NoData from './NoData.vue'
import Status from './Status.vue'
import Terminal from './Terminal.vue'
import '../../css/form.css'

/**
 * The agent that reads a folder without Jig. It is one socket: leaving the page ends it, and the
 * documents it proposed are kept by the daemon, not here.
 */
const props = defineProps<{ path: string; proposed: boolean; busy: boolean; refusal: string }>()
const emit = defineEmits<{ ready: []; stopped: []; without: [] }>()

let done = false
const terminal = useTerminal((signal) => tell<Ticket>('/connect/read', signal, { path: props.path, ...(short.value && { short: true }) }), (result) => {
    if (done || (result as { ready?: unknown } | null)?.ready !== true) return
    done = true
    emit('ready')
})
const { state, why, notice, session } = terminal
const live = computed(() => state.value === 'opening' || state.value === 'working')

const since = ref(0)
const now = ref(0)
const minutes = computed(() => Math.max(0, Math.floor((now.value - since.value) / 60000)))
function start() {
    done = false
    since.value = now.value = Date.now()
    terminal.open()
}
let tick: ReturnType<typeof setInterval> | undefined

/** What has come of it is asked anew once the socket is closed. */
function stop() {
    if (live.value) terminal.close(() => emit('stopped'))
    else emit('stopped')
}

function ask(event: BeforeUnloadEvent) {
    if (!terminal.busy()) return
    event.preventDefault()
    event.returnValue = ''
}
const stopButton = ref<HTMLButtonElement>()
onMounted(() => {
    window.addEventListener('beforeunload', ask)
    window.addEventListener('pagehide', terminal.leave)
    tick = setInterval(() => (now.value = Date.now()), 1000)
    start()
})
onBeforeUnmount(() => {
    window.removeEventListener('beforeunload', ask)
    window.removeEventListener('pagehide', terminal.leave)
    clearInterval(tick)
    terminal.close()
})
</script>

<template>
    <div class="content">
        <div class="cn-screen">
            <div class="cn-lead">
                <h2>The agent reads the code</h2>
                <p class="c2">It works in a copy and changes nothing. It asks where the code gives no answer. When it is done, the texts are shown here.</p>
                <p v-if="state === 'working'"><Status :said="{ label: 'Running', tone: 'run', icon: 'running' }" /> <span class="c3">{{ minutes }} min</span> <span class="c3">Cost: <NoData why="Claude Code gives its estimate when the conversation ends" /> until it ends</span></p>
                <p v-if="state === 'opening'" class="c2" role="status">Starting the agent. Reel makes a copy of the folder first.</p>
                <p v-if="notice" role="status">{{ notice }}</p>
                <p v-if="state === 'lost'" class="tone-fail" role="alert">The connection broke, so Reel stopped the agent. The folder is as it was.</p>
                <p v-if="state === 'failed' || state === 'broken-off'" class="tone-fail" role="alert">{{ why }}</p>
                <p v-if="state === 'ended' && !done" role="status">The agent proposed nothing.</p>
                <p v-if="refusal" class="tone-fail" role="alert">{{ refusal }}</p>
            </div>
            <Terminal v-if="state !== 'none' && state !== 'failed'" :key="session" :terminal="terminal" @leave="stopButton?.focus()" />
        </div>
    </div>
    <div class="cn-bar">
        <p class="c2">{{ live ? 'Leaving or reloading this page ends the conversation, and it would begin anew. The folder stays as it is.' : 'The folder stays as it is.' }}</p>
        <div class="actions">
            <button v-if="live" ref="stopButton" type="button" class="btn" @click="stop">Stop the agent</button>
            <template v-else-if="!done">
                <button v-if="proposed" type="button" class="btn" @click="stop">Back to the documents</button>
                <button v-else type="button" class="btn" :disabled="busy" @click="emit('without')">{{ busy ? 'Connecting' : 'Connect without it' }}</button>
                <button type="button" class="btn primary" :disabled="busy" @click="start">Try again</button>
            </template>
        </div>
    </div>
</template>
