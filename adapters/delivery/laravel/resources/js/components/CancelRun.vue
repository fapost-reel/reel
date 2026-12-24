<script setup lang="ts">
import { ref, watch } from 'vue'
import type { Run } from '../types'

/** "Cancel run" for a run that is not finished, confirmed in place. */
const props = defineProps<{ run: Run; busy: boolean }>()
const emit = defineEmits<{ cancel: [data: Record<string, unknown>] }>()

const asked = ref(false)
const why = ref('')
watch(
    () => props.run.id,
    () => {
        asked.value = false
        why.value = ''
    },
)

function confirm() {
    asked.value = false
    emit('cancel', why.value.trim() ? { why: why.value.trim() } : {})
}
</script>

<template>
    <span v-if="['running', 'waiting', 'ready'].includes(run.status)" class="cancel-run" @keydown.escape="asked = false">
        <span v-if="run.cancelling" class="c2" role="status">Cancelling</span>
        <template v-else-if="asked">
            <span>Cancel this run?</span>
            <input v-model="why" type="text" class="field" maxlength="1000" aria-label="Why the run is cancelled" placeholder="Why (optional)" />
            <button type="button" class="btn danger" :disabled="busy" @click="confirm">Cancel the run</button>
            <button type="button" class="btn ghost" @click="asked = false">Keep it</button>
        </template>
        <button v-else type="button" class="btn" :disabled="busy" @click="asked = true">Cancel run</button>
    </span>
</template>
