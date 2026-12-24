<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { Run } from '../types'

/** "Pause" for a run that works or waits for a place, and what was asked until the run has paused. */
const props = defineProps<{ run: Run; busy: boolean }>()
const emit = defineEmits<{ act: [path: string, data: Record<string, unknown>] }>()

const asked = ref(false)
const why = ref('')
watch(
    () => props.run.id,
    () => (asked.value = false),
)

/** The stage that works, or the one that begins next. */
const stage = computed(() => {
    const stages = props.run.stages
    const at = stages.find((s) => s.nodes.some((n) => ['running', 'pending', 'waiting'].includes(n.status)))
    return (at ?? stages.find((s) => s.nodes.length === 0 && !s.before))?.name ?? 'this stage'
})
const open = computed(() => (props.run.status === 'running' || props.run.status === 'ready') && !props.run.cancelling)

function ask() {
    why.value = ''
    asked.value = true
}

function pause() {
    asked.value = false
    emit('act', 'pause', why.value.trim() ? { why: why.value.trim() } : {})
}
</script>

<template>
    <span v-if="open" class="run-control" @keydown.escape="asked = false">
        <template v-if="run.pause">
            <span class="c2" role="status">Pause requested. {{ stage }} finishes first.</span>
            <button type="button" class="btn" :disabled="busy" @click="emit('act', 'resume', {})">Take it back</button>
        </template>
        <template v-else-if="asked">
            <span>Pause when {{ stage }} has finished?</span>
            <input v-model="why" type="text" class="field" maxlength="1000" aria-label="Why the run is paused" placeholder="Why (optional)" />
            <button type="button" class="btn" :disabled="busy" @click="pause">Pause the run</button>
            <button type="button" class="btn ghost" @click="asked = false">Keep going</button>
        </template>
        <button v-else type="button" class="btn" :disabled="busy" @click="ask">Pause</button>
    </span>
</template>
