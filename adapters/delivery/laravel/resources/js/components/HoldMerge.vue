<script setup lang="ts">
import { ref } from 'vue'

/** "Do not merge" while the checks of a pull request are waited for, confirmed in place. */
defineProps<{ busy: boolean }>()
const emit = defineEmits<{ hold: [data: Record<string, unknown>] }>()

const confirming = ref(false)
const why = ref('')

function hold() {
    confirming.value = false
    emit('hold', why.value.trim() ? { why: why.value.trim() } : {})
}
</script>

<template>
    <div class="actions" @keydown.escape="confirming = false">
        <template v-if="confirming">
            <input v-model="why" type="text" class="field" maxlength="1000" aria-label="Why it is not merged" placeholder="Why (optional)" />
            <button type="button" class="btn" :disabled="busy" @click="hold">Leave it open</button>
            <button type="button" class="btn ghost" @click="confirming = false">Let it merge</button>
        </template>
        <button v-else type="button" class="btn" :disabled="busy" @click="confirming = true">Do not merge</button>
    </div>
</template>
