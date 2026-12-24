<script setup lang="ts">
import { ref, watch } from 'vue'

/** "Stop this stage" for the attempt that works, confirmed in place. */
const props = defineProps<{ stage: string; attempt: string; asked: boolean; busy: boolean }>()
const emit = defineEmits<{ stop: [data: Record<string, unknown>] }>()

const confirming = ref(false)
const why = ref('')
// Another attempt is another question.
watch(
    () => props.attempt,
    () => (confirming.value = false),
)

function ask() {
    why.value = ''
    confirming.value = true
}

function stop() {
    confirming.value = false
    emit('stop', { attempt: props.attempt, ...(why.value.trim() && { why: why.value.trim() }) })
}
</script>

<template>
    <div class="stop-stage" @keydown.escape="confirming = false">
        <span v-if="asked" class="c2" role="status">Stopping</span>
        <template v-else-if="confirming">
            <p v-if="stage === 'ship'">Stop ship now? What has begun to be pushed is finished first.</p>
            <p v-else>Stop {{ stage }} now? The files it has changed stay, and running it again goes on from them.</p>
            <input v-model="why" type="text" class="field" maxlength="1000" aria-label="Why the stage is stopped" placeholder="Why (optional)" />
            <button type="button" class="btn danger" :disabled="busy" @click="stop">Stop the stage</button>
            <button type="button" class="btn ghost" @click="confirming = false">Let it work</button>
        </template>
        <button v-else type="button" class="btn" :disabled="busy" @click="ask">Stop this stage</button>
    </div>
</template>
