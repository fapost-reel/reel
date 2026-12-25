<script setup lang="ts">
import { ref } from 'vue'
import type { Intervention, JournalEvent, Stage } from '../types'
import History from './History.vue'
import Journal from './Journal.vue'

/** Beside the node: the journal of the run, which is open at first, or the decisions about it. */
defineProps<{ events: JournalEvent[]; stages: Stage[]; older: boolean; live: boolean; history: Intervention[] }>()
defineEmits<{ older: [] }>()

const tab = ref<'Decisions' | 'Journal'>('Journal')
const tabs = ['Decisions', 'Journal'] as const
</script>

<template>
    <component
        :is="tab === 'Journal' ? Journal : History"
        v-bind="tab === 'Journal' ? { events, stages, older, live, onOlder: () => $emit('older') } : { entries: history }"
    >
        <template #switch>
            <span class="seg" role="group" aria-label="Show">
                <button v-for="t in tabs" :key="t" type="button" :aria-pressed="tab === t" @click="tab = t">{{ t }}</button>
            </span>
        </template>
    </component>
</template>
