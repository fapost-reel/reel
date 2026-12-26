<script setup lang="ts">
import { computed } from 'vue'
import { day, duration, minutes } from '../format'
import { saidBy } from '../status'
import type { Run, Waiting } from '../types'
import Changes from './Changes.vue'
import Icon from './Icon.vue'

/** A run that is paused. It asks the person for nothing, so it is quiet. */
const props = defineProps<{ run: Run; waiting: Waiting; busy: boolean; clock: number; address: string }>()
const emit = defineEmits<{ act: [path: string, data: Record<string, unknown>] }>()

const since = computed(() => props.run.pause?.since)
const length = computed(() => (since.value ? Math.max(0, props.clock - Date.parse(since.value)) : null))
/** More than a day is counted in days. */
const days = computed(() => Math.floor((length.value ?? 0) / 86_400_000))
const lasted = computed(() => {
    if (length.value === null) return ''
    return ', ' + (days.value ? days.value + (days.value === 1 ? ' day' : ' days') : duration(length.value))
})
// The hour alone says little of another day.
const said = (at: string) => (days.value ? day(at) + ' ' : '') + minutes(Date.parse(at))
</script>

<template>
    <section class="dock quiet" aria-label="Paused">
        <p class="dock-kicker"><Icon name="paused" />Paused before {{ waiting.stage || 'the next stage' }}{{ lasted }}</p>
        <p v-if="run.pause" class="c2">{{ saidBy(run.pause, said(run.pause.at)) }}</p>
        <p class="c2">
            Nothing of this run is working.
            {{ run.mode === 'manual' && !run.fix ? 'The project folder stays taken by it.' : run.fix ? 'Your project folder is free.' : 'Its place is free for other tasks.' }}
        </p>
        <Changes :address="address" :stop="waiting.stop">
            <button type="button" class="btn primary" :disabled="busy" @click="emit('act', 'resume', { node: waiting.node, stop: waiting.stop })">Resume</button>
        </Changes>
    </section>
</template>
