<script setup lang="ts">
import { ref } from 'vue'
import type { Gate } from '../types'

/** The design a run waits with, whole; after an answer, what changed since it. */
defineProps<{ gate: Gate }>()
const whole = ref(false)
</script>

<!-- The design holds the agent's words: interpolated only, never markup. -->
<template>
    <section class="design" aria-labelledby="design-title">
        <div class="design-head">
            <h2 id="design-title">{{ gate.changes ? 'Design, changed since your answer' : 'Design' }}</h2>
            <button v-if="gate.changes" type="button" class="btn" @click="whole = !whole">{{ whole ? 'Show what changed' : 'Show the whole design' }}</button>
        </div>
        <pre v-if="!gate.changes || whole" class="artifact-text whole">{{ gate.text }}</pre>
        <template v-else>
            <pre v-for="(section, i) in gate.changes.changed" :key="i" class="artifact-text whole">{{ section.text }}</pre>
            <p v-if="gate.changes.same.length" class="c2">Not changed: {{ gate.changes.same.join(', ') }}</p>
            <p v-if="gate.changes.gone.length" class="c2">Removed: {{ gate.changes.gone.join(', ') }}</p>
        </template>
    </section>
</template>
