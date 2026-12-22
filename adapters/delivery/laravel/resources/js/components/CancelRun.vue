<script setup lang="ts">
import { ref, watch } from 'vue'
import type { Run } from '../types'

/** "Cancel run" for a run that is not finished, confirmed in place. */
const props = defineProps<{ run: Run; busy: boolean }>()
const emit = defineEmits<{ cancel: [] }>()

const asked = ref(false)
watch(
    () => props.run.id,
    () => (asked.value = false),
)

function confirm() {
    asked.value = false
    emit('cancel')
}
</script>

<template>
    <span v-if="['running', 'waiting', 'ready'].includes(run.status)" class="cancel-run" @keydown.escape="asked = false">
        <span v-if="run.cancelling" class="c2" role="status">Cancelling</span>
        <template v-else-if="asked">
            <span>Cancel this run?</span>
            <button type="button" class="btn danger" :disabled="busy" @click="confirm">Cancel the run</button>
            <button type="button" class="btn ghost" @click="asked = false">Keep it</button>
        </template>
        <button v-else type="button" class="btn" :disabled="busy" @click="asked = true">Cancel run</button>
    </span>
</template>
