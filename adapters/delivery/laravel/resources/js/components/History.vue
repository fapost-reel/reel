<script setup lang="ts">
import { computed } from 'vue'
import { useForge } from '../forge'
import { talked, what, when, who, why } from '../history'
import type { Intervention } from '../types'

/** Who decided about the run, when and why; the newest is first. */
const props = defineProps<{ entries: Intervention[] }>()
const forge = useForge()
const newestFirst = computed(() => props.entries.map((entry, i) => ({ entry, talk: talked(props.entries, i) })).reverse())
</script>

<!-- Reasons and questions hold the words of people and agents: interpolated only, never markup. -->
<template>
    <section class="journal history" aria-label="Decisions">
        <h2>Decisions <slot name="switch" /></h2>
        <p v-if="entries.length === 0" class="c2">Nobody has decided anything about this run.</p>
        <ul v-else>
            <li v-for="({ entry, talk }, i) in newestFirst" :key="entries.length - i">
                <time class="c3" :datetime="entry.at">{{ when(entry.at) }}</time>
                <span>
                    <b :title="entry.client ? 'In a ' + entry.client + ' conversation' : undefined">{{ who(entry.by) }}</b> {{ what(entry, forge, talk) }}<span v-if="entry.stage" class="c3"> · {{ entry.stage }}</span>
                    <span v-if="why(entry, talk)" class="c2 history-why">{{ why(entry, talk) }}</span>
                </span>
            </li>
        </ul>
    </section>
</template>
