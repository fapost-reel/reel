<script setup lang="ts">
import { computed } from 'vue'
import { duration, minutes } from '../format'
import { saidBy } from '../status'
import type { Run, Waiting } from '../types'
import Icon from './Icon.vue'

/** A run that is paused. It asks the person for nothing, so it is quiet. */
const props = defineProps<{ run: Run; waiting: Waiting; busy: boolean; clock: number }>()
const emit = defineEmits<{ act: [path: string, data: Record<string, unknown>] }>()

const since = computed(() => props.run.pause?.since)
const lasted = computed(() => (since.value ? ', ' + duration(Math.max(0, props.clock - Date.parse(since.value))) : ''))
</script>

<template>
    <section class="dock quiet" aria-label="Paused">
        <p class="dock-kicker"><Icon name="paused" />Paused before {{ waiting.stage || 'the next stage' }}{{ lasted }}</p>
        <p v-if="run.pause" class="c2">{{ saidBy(run.pause, minutes(Date.parse(run.pause.at))) }}</p>
        <p class="c2">
            Nothing of this run is working.
            {{ run.mode === 'manual' ? 'The project folder stays taken by it.' : 'Its place is free for other tasks.' }}
        </p>
        <div class="actions">
            <button type="button" class="btn primary" :disabled="busy" @click="emit('act', 'resume', { node: waiting.node, stop: waiting.stop })">Resume</button>
        </div>
    </section>
</template>
