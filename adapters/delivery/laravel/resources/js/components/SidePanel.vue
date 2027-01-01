<script setup lang="ts">
import { ref } from 'vue'
import type { Intervention, JournalEvent, Outside, Stage } from '../types'
import History from './History.vue'
import Journal from './Journal.vue'
import JournalRaw from './JournalRaw.vue'

/** Beside the node: the journal of the run, which is open at first, or the decisions about it. */
const props = defineProps<{
    events: JournalEvent[]
    stages: Stage[]
    older: boolean
    live: boolean
    history: Intervention[]
    outside?: Outside[]
    root?: string
    repairs?: number
    resolves?: boolean
    now?: number
}>()
defineEmits<{ older: [] }>()

const tab = ref<'Decisions' | 'Journal'>('Journal')
const tabs = ['Decisions', 'Journal'] as const
/** The journal as records rather than in words. */
const raw = ref(false)

const shown = () => {
    const { events, stages, older, live } = props
    if (raw.value) return { events, stages, older, live }
    return { events, stages, older, live, history: props.history, outside: props.outside, root: props.root ?? '', repairs: props.repairs ?? 0, resolves: props.resolves, now: props.now ?? 0 }
}
</script>

<template>
    <component
        :is="tab === 'Decisions' ? History : raw ? JournalRaw : Journal"
        v-bind="tab === 'Journal' ? { ...shown(), onOlder: () => $emit('older') } : { entries: history }"
    >
        <template #switch>
            <span class="seg" role="group" aria-label="Show">
                <button v-for="t in tabs" :key="t" type="button" :aria-pressed="tab === t" @click="tab = t">{{ t }}</button>
            </span>
            <button v-if="tab === 'Journal'" type="button" class="btn small" :aria-pressed="raw" @click="raw = !raw">Raw</button>
        </template>
    </component>
</template>
