<script setup lang="ts">
import { computed } from 'vue'
import { time } from '../format'
import type { JournalEvent, Stage } from '../types'

const props = defineProps<{ events: JournalEvent[]; stages: Stage[]; older: boolean; live: boolean }>()
defineEmits<{ older: [] }>()

const newestFirst = computed(() => [...props.events].reverse())

const subjects = computed(() => {
    const names = new Map<string, string>()
    for (const stage of props.stages) {
        for (const node of stage.nodes) {
            names.set(node.id, stage.name)
            for (const attempt of node.attempts) names.set(attempt.id, stage.name + ', attempt ' + attempt.number)
        }
    }
    return names
})

/** What the event is about and why; who did it only when nothing else is known. */
function detail(event: JournalEvent) {
    const subject = subjects.value.get(event.attempt) ?? subjects.value.get(event.node)
    // Some events give the stage's own name as the reason.
    const reason = subject?.split(', ')[0] === event.reason ? '' : event.reason
    return [subject, reason].filter(Boolean).join(', ') || event.actor
}

const tones: Record<string, string> = {
    'attempt.running': 'tone-run',
    'node.waiting': 'tone-wait',
    'run.waiting': 'tone-wait',
    'attempt.failed': 'tone-fail',
}
/** A pause asks nobody for anything, so it is not in the colour of waiting. */
const tone = (event: JournalEvent) => (event.type === 'run.waiting' && event.reason === 'paused' ? 'c2' : (tones[event.type] ?? 'c2'))
</script>

<template>
    <section class="journal" aria-label="Journal">
        <h2>Journal <span v-if="live" class="tone-run">Live</span> <slot name="switch" /></h2>
        <p v-if="events.length === 0" class="c2">No events yet.</p>
        <ul v-else>
            <li v-for="event in newestFirst" :key="event.seq">
                <time class="c3" :datetime="event.at">{{ time(event.at) }}</time>
                <code class="event-type" :class="tone(event)">{{ event.type }}</code>
                <span class="c2 event-detail" :title="detail(event)">{{ detail(event) }}</span>
            </li>
        </ul>
        <button v-if="older" type="button" class="btn small" @click="$emit('older')">Load older</button>
    </section>
</template>
