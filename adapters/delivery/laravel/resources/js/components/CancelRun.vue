<script setup lang="ts">
import type { Run } from '../types'
import CancelAsk from './CancelAsk.vue'

/** "Cancel run" for a run that is not finished, whatever it does. */
defineProps<{ run: Run; busy: boolean }>()
defineEmits<{ cancel: [data: Record<string, unknown>] }>()
</script>

<template>
    <template v-if="['running', 'waiting', 'ready'].includes(run.status)">
        <span v-if="run.cancelling" class="cancel-run c2" role="status">Cancelling</span>
        <CancelAsk v-else :key="run.id" :busy="busy" label="Cancel run" @cancel="$emit('cancel', $event)" />
    </template>
</template>
