<script setup lang="ts">
import { computed } from 'vue'
import { useAction } from '../actions'
import { minutes } from '../format'
import type { Run, Talk, Waiting } from '../types'
import Icon from './Icon.vue'

/**
 * A conversation that holds the run without a terminal here: open in another window, or broken off.
 * The dock of another stop would offer to close the run, so this stands in its place.
 */
const props = defineProps<{ address: string; run: Run; waiting: Waiting | null; talk: Talk | null; elsewhere: boolean }>()
const emit = defineEmits<{ again: [] }>()

const { busy, refusal, post } = useAction()

const stage = computed(() => props.talk?.stage || props.waiting?.stage || 'this stage')
const waits = computed(() => props.run.status === 'waiting')
const before = computed(() => props.talk?.before || (waits.value ? props.waiting?.stage : '') || '')
const working = computed(() => props.run.stages.find((s) => s.nodes.some((n) => n.id === props.run.stoppable?.node))?.name ?? '')
const happened = computed(() => {
    const ended = props.talk?.ended ? 'It ' + (props.talk.how === 'not started' ? 'was tried' : 'broke off') + ' at ' + minutes(Date.parse(props.talk.ended)) + '. ' : ''
    return ended + (working.value
        ? 'Nothing was agreed. ' + working.value + ' is still working. When it has finished, the run waits.'
        : 'Nothing was agreed, and nothing of this run is working.')
})
</script>

<template>
    <section v-if="elsewhere" class="dock quiet" aria-label="Conversation">
        <p>The conversation about {{ stage }} is open in another window.</p>
        <p class="c2">End it there, or close that window.</p>
    </section>
    <section v-else class="dock" :class="{ quiet: !waits }" aria-label="Conversation broke off">
        <p v-if="waits" class="dock-kicker tone-wait"><Icon name="waiting" />Waiting for you<template v-if="before"> before {{ before }}</template></p>
        <p><b>The conversation about {{ stage }} {{ talk?.how === 'not started' ? 'did not start' : 'broke off' }}.</b></p>
        <p class="c2">{{ happened }}</p>
        <p v-if="talk?.note" class="c2">{{ talk.note }}</p>
        <p v-if="refusal" class="tone-fail" role="alert">{{ refusal }}</p>
        <div class="actions">
            <button type="button" class="btn primary" :disabled="busy" @click="post(address + '/talk/leave')">Go on</button>
            <button v-if="talk" type="button" class="btn" :disabled="busy" @click="emit('again')">Discuss {{ stage }} again</button>
        </div>
    </section>
</template>
