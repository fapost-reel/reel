<script setup lang="ts">
import { ref } from 'vue'

/** The one way a page cancels a run: a button that says so, and a question in its place. */
// Its parent keys it by what the cancel answers, so an open question never passes to another stop.
defineProps<{ busy: boolean; label?: string; primary?: boolean; danger?: boolean; noReason?: boolean }>()
const emit = defineEmits<{ cancel: [data: Record<string, unknown>] }>()

const asked = ref(false)
const why = ref('')

function confirm() {
    asked.value = false
    emit('cancel', why.value.trim() ? { why: why.value.trim() } : {})
}
</script>

<template>
    <span class="cancel-run" @keydown.escape="asked = false">
        <template v-if="asked">
            <span>Cancel this run?</span>
            <input v-if="!noReason" v-model="why" type="text" class="field" maxlength="1000" aria-label="Why the run is cancelled" placeholder="Why (optional)" />
            <button type="button" class="btn danger" :disabled="busy" @click="confirm">Cancel the run</button>
            <button type="button" class="btn ghost" @click="asked = false">Keep it</button>
        </template>
        <button v-else type="button" class="btn" :class="{ primary, danger }" :disabled="busy" @click="asked = true">{{ label ?? 'Cancel the run' }}</button>
    </span>
</template>
