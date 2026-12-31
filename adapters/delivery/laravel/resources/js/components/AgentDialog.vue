<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { tell } from '../actions'
import type { Draft } from '../draft'
import { useTerminal, type Ticket } from '../terminal'
import { short } from '../view'
import Terminal from './Terminal.vue'

/**
 * The conversation with an agent that ends in the brief of a new task, written into the draft of the
 * form. It never creates or starts anything, and never takes away what a person typed.
 */
const props = defineProps<{ project: string; draft: Draft; unavailable: string }>()
const emit = defineEmits<{ edited: [field: string] }>()

type Brief = Pick<Draft, 'title' | 'id' | 'goal'>

/** The brief that waits for the person, because the form has their text. */
const offered = ref<Brief>()
/** What became of the form. */
const outcome = ref<'' | 'written' | 'kept' | 'unreadable'>('')

const terminal = useTerminal((signal) => {
    const { title, id, goal, talk } = props.draft
    return tell<Ticket & { talk?: string }>('/projects/' + props.project + '/tasks/dialog', signal, { title, id, goal, ...(talk && { talk }), ...(short.value && { short: true }) }).then((given) => {
        // The task made of this form takes over what was said.
        if (given.talk) props.draft.talk = given.talk
        return given
    })
}, receive)
const { state, why, notice, session } = terminal

/** What the agent wrote is data: anything but a brief changes nothing. */
function parse(value: unknown): Brief | undefined {
    if (!value || typeof value !== 'object') return
    const { title, id = '', goal } = value as Record<string, unknown>
    if (typeof title === 'string' && typeof id === 'string' && typeof goal === 'string') return { title, id, goal }
}

function write(brief: Brief) {
    // An id the agent left out is no wish to clear the form's, which may hold the number of an issue.
    Object.assign(props.draft, brief, { id: brief.id || props.draft.id })
    for (const field of ['title', 'id', 'goal']) emit('edited', field)
    offered.value = undefined
    outcome.value = 'written'
}

function receive(value: unknown) {
    const brief = parse(value)
    if (!brief) return void (outcome.value = 'unreadable')
    if (!props.draft.title && !props.draft.id && !props.draft.goal) return write(brief)
    offered.value = brief
    outcome.value = ''
}

function keep() {
    offered.value = undefined
    outcome.value = 'kept'
}

function start() {
    outcome.value = ''
    terminal.open()
}

const root = ref<HTMLElement>()
const closer = ref<HTMLButtonElement>()
async function close() {
    terminal.close()
    outcome.value = ''
    await nextTick()
    root.value?.querySelector<HTMLElement>('button')?.focus()
}

/** The task is created: nothing of the conversation belongs to the next one. */
function done() {
    terminal.close()
    offered.value = undefined
    outcome.value = ''
}
defineExpose({ done })

// A browser asks before a reload or a closed tab while there is an agent, or its brief, to lose.
function ask(event: BeforeUnloadEvent) {
    if (!terminal.busy() && !offered.value) return
    event.preventDefault()
    event.returnValue = ''
}
onMounted(() => {
    window.addEventListener('beforeunload', ask)
    window.addEventListener('pagehide', terminal.leave)
})
onBeforeUnmount(() => {
    window.removeEventListener('beforeunload', ask)
    window.removeEventListener('pagehide', terminal.leave)
    terminal.close()
})
</script>

<template>
    <section ref="root" class="agent-dialog" :class="{ open: state !== 'none' }" aria-label="Dialog with the agent">
        <div v-if="state === 'none'" class="agent-row">
            <button type="button" class="btn" :disabled="!!unavailable" @click="start">Discuss with the agent</button>
            <p v-if="unavailable" class="c3">{{ unavailable }}</p>
        </div>
        <h2 v-else>Agent</h2>

        <p v-if="state === 'opening'" class="c2" role="status">Starting the agent. Reel makes a copy of the project first.</p>
        <p v-if="state === 'lost'" class="agent-said tone-fail" role="alert">
            The connection broke, so Reel stopped the agent.<template v-if="outcome !== 'written'"> The form is as it was.</template>
        </p>
        <p v-if="state === 'failed' || state === 'broken-off'" class="agent-said tone-fail" role="alert">{{ why }}</p>
        <p v-if="notice" class="agent-said" role="status">{{ notice }}</p>

        <Terminal v-if="state !== 'none' && state !== 'failed'" :key="session" :terminal="terminal" @leave="closer?.focus()" />

        <div v-if="offered" class="banner quiet" role="status">
            <span class="banner-text">The agent wrote a brief. The form has your text.</span>
            <button type="button" class="btn small" @click="write(offered)">Use the agent's brief</button>
            <button type="button" class="btn small" @click="keep">Keep mine</button>
        </div>
        <p v-else-if="outcome === 'written'" class="agent-said" role="status">The brief is in the form. Check it, then add it to the queue or start it.</p>
        <p v-else-if="outcome === 'kept'" class="agent-said" role="status">The form is as you had it.</p>
        <p v-else-if="outcome === 'unreadable'" class="agent-said tone-fail" role="alert">The agent's brief could not be read. The form is as it was.</p>
        <p v-else-if="state === 'ended'" class="agent-said" role="status">The agent ended without a brief. The form is as it was.</p>

        <!-- After the screen, so that a keyboard that leaves it goes on from here to the form. -->
        <div v-if="state !== 'none'" class="agent-row">
            <button v-if="state !== 'opening' && state !== 'working'" type="button" class="btn" :disabled="!!unavailable" @click="start">{{ state === 'failed' ? 'Try again' : 'Start again' }}</button>
            <button ref="closer" type="button" class="btn ghost" @click="close">Close</button>
        </div>
    </section>
</template>
