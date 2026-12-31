<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { tell, useAction } from '../actions'
import { useTerminal, type Ticket } from '../terminal'
import type { Run } from '../types'
import { short } from '../view'
import Icon from './Icon.vue'
import Terminal from './Terminal.vue'

/**
 * The terminal of a conversation about one step, in the dock's place. It opens with the component and
 * is one socket: the component going stops the agent. What the talk came to is the run's to say.
 */
const props = defineProps<{ address: string; run: Run; node: string; stage: string; ask: string; continues: boolean; note: string }>()
const emit = defineEmits<{ started: [name: string]; ended: []; broke: [why: string] }>()

const name = ref('')
/** "End the conversation" was pressed: whatever ends the socket now was asked for. */
const ending = ref(false)
const { busy, refusal, post } = useAction()

const terminal = useTerminal(async (signal) => {
    const given = await tell<Ticket & { talk?: string }>(props.address + '/talk', signal, { node: props.node, ...(short.value && { short: true }) })
    name.value = given.talk ?? ''
    if (name.value) emit('started', name.value)
    return given
}, () => {})
const { state, why, notice, session } = terminal

watch(state, (now) => {
    // After the press any end is the one asked for, though it may come before Reel's answer.
    if (now === 'ended' || (ending.value && ['broken-off', 'lost', 'failed'].includes(now))) emit('ended')
    else if (now === 'broken-off') emit('broke', why.value)
    else if (now === 'lost') emit('broke', 'The connection broke, so Reel stopped the agent.')
})

const finished = computed(() => ['completed', 'failed', 'cancelled', 'superseded'].includes(props.run.status))
/** The stage an attempt works at, which the conversation does not stop. */
const working = computed(() => props.run.stages.find((s) => s.nodes.some((n) => n.id === props.run.stoppable?.node))?.name ?? '')
const meanwhile = computed(() => {
    if (working.value) return working.value + ' goes on working. When it has finished, the run waits for this conversation.'
    return 'The agent answers and changes nothing.' + (finished.value ? '' : ' The run waits meanwhile.')
})

function end() {
    // With no name yet there is nothing for Reel to end: closing the socket is all.
    if (!name.value) {
        terminal.close()
        return emit('ended')
    }
    ending.value = true
    // Refused, or no answer: the conversation goes on.
    post(props.address + '/talk/end', { talk: name.value }, { onFinish: () => refusal.value && (ending.value = false) })
}

const ender = ref<HTMLButtonElement>()
// Where the focus was, to give it back.
let from: Element | null = null

function stay(event: BeforeUnloadEvent) {
    if (!terminal.busy()) return
    event.preventDefault()
    event.returnValue = ''
}
onMounted(async () => {
    from = document.activeElement
    window.addEventListener('beforeunload', stay)
    window.addEventListener('pagehide', terminal.leave)
    void terminal.open()
    // In the conversation, so that the screen takes the focus when it is there.
    await nextTick()
    ender.value?.focus()
})
onBeforeUnmount(() => {
    window.removeEventListener('beforeunload', stay)
    window.removeEventListener('pagehide', terminal.leave)
    terminal.close()
    if (from instanceof HTMLElement && from.isConnected) void nextTick(() => (document.activeElement === document.body ? (from as HTMLElement).focus() : undefined))
})
</script>

<template>
    <section class="conversation" :aria-label="'Conversation about ' + stage">
        <div class="conversation-bar">
            <h2>{{ state === 'failed' ? 'Discuss ' : 'Discussing ' }}{{ stage }}</h2>
            <p v-if="state !== 'failed'" class="c2">{{ meanwhile }}</p>
            <div v-if="state === 'failed'" class="actions">
                <button type="button" class="btn" @click="terminal.open()">Try again</button>
                <button type="button" class="btn ghost" @click="emit('ended')">Close</button>
            </div>
            <button v-else ref="ender" type="button" class="btn" :disabled="busy || ending" @click="end">{{ ending ? 'Ending' : 'End the conversation' }}</button>
        </div>
        <p v-if="refusal" class="conversation-line tone-fail" role="alert">{{ refusal }}</p>
        <p v-if="ask" class="conversation-line c2"><Icon name="pending" />{{ ask }} Nothing can be run again from here, so you can only ask.</p>
        <p v-if="continues && state !== 'failed'" class="conversation-line c2">The conversation goes on from where it stopped.</p>
        <p v-if="state === 'opening'" class="conversation-line c2" role="status">Starting the agent. Reel makes a copy of the code first.</p>
        <p v-if="state === 'failed'" class="conversation-line tone-fail" role="alert">{{ why }}</p>
        <p v-if="notice" class="conversation-line" role="status">{{ notice }}</p>
        <p v-if="note" class="conversation-line c2" role="status">{{ note }}</p>
        <Terminal v-if="state !== 'failed'" :key="session" :terminal="terminal" @leave="ender?.focus()" />
    </section>
</template>
