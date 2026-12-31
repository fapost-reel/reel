<script setup lang="ts">
import { setShort, short } from '../view'

/** shown is the view of the conversation beside it, where there is one and it is known. */
withDefaults(defineProps<{ shown?: boolean }>(), { shown: undefined })
</script>

<template>
    <div class="view-switch">
        <div class="seg" role="group" aria-label="View of conversations">
            <button type="button" :aria-pressed="!short" @click="setShort(false)">Detailed</button>
            <button type="button" :aria-pressed="short" @click="setShort(true)">Short</button>
        </div>
        <span v-if="shown !== undefined && shown !== short" class="c3" role="status">Acts from the next conversation.</span>
    </div>
</template>
