<script setup lang="ts">
import { computed, ref } from 'vue'
import { time } from '../format'
import { unreadWhy } from '../journal'
import type { JournalEvent, Stage } from '../types'

/** The records as they are written: where a cause is looked for. */
const props = defineProps<{ events: JournalEvent[]; stages: Stage[]; older: boolean; live: boolean }>()
defineEmits<{ older: [] }>()

const newestFirst = computed(() => [...props.events].reverse())

/** The rows that are unfolded, by their place in the journal. */
const open = ref(new Set<number>())
const toggle = (seq: number) => (open.value.has(seq) ? open.value.delete(seq) : open.value.add(seq))

const subjects = computed(() => {
    const names = new Map<string, string>()
    for (const stage of props.stages) {
        for (const [i, node] of stage.nodes.entries()) {
            const name = i === 0 ? stage.name : stage.name + ', round ' + (i + 1)
            names.set(node.id, name)
            for (const attempt of node.attempts) names.set(attempt.id, name + ', attempt ' + attempt.number)
        }
    }
    return names
})

// The reason of a conversation's events begins with its name, which tells a person nothing.
const names = computed(() => new Set(props.events.filter((e) => e.type === 'talk.started').map((e) => e.reason)))
const ends: Record<string, string> = { ended: 'nothing agreed', agreement: 'an agreement written', 'broken off': 'broke off', held: 'ended, the run stays held', 'not started': 'did not start' }

function told(event: JournalEvent) {
    const [, ...rest] = event.reason.split(' ')
    if (event.type === 'talk.started' || event.type === 'decision.agreement') return ''
    // The reason of a reading is its digest.
    if (event.type === 'pull.reviews') return 'read'
    if (event.type === 'pull.reviews_unread') return unreadWhy(event.reason)
    if (event.type === 'talk.drafted') return ends.agreement
    if (event.type === 'talk.ended') return ends[rest.join(' ')] ?? rest.join(' ')
    if (event.type === 'run.waiting' && event.reason === 'discussed') return 'a conversation'
    return names.value.has(event.reason) ? '' : event.reason
}

/** What the event is about and why; who did it only when nothing else is known. */
function detail(event: JournalEvent) {
    const subject = subjects.value.get(event.attempt) ?? subjects.value.get(event.node)
    // Some events give the stage's own name as the reason.
    const reason = subject?.split(', ')[0] === event.reason ? '' : told(event)
    return [subject, reason].filter(Boolean).join(', ') || event.actor
}

const tones: Record<string, string> = {
    'attempt.running': 'tone-run',
    'node.waiting': 'tone-wait',
    'run.waiting': 'tone-wait',
    'external.waiting': 'tone-wait',
    'attempt.failed': 'tone-fail',
}
/** A pause asks nobody for anything, so it is not in the colour of waiting. */
const tone = (event: JournalEvent) => (event.type === 'run.waiting' && event.reason === 'paused' ? 'c2' : (tones[event.type] ?? 'c2'))
</script>

<template>
    <section class="journal journal-raw" aria-label="Journal">
        <h2>Journal <span v-if="live" class="tone-run">Live</span> <slot name="switch" /></h2>
        <p v-if="events.length === 0" class="c2">No events yet.</p>
        <ul v-else>
            <li v-for="event in newestFirst" :key="event.seq" :class="{ open: open.has(event.seq) }">
                <time class="c3" :datetime="event.at">{{ time(event.at) }}</time>
                <button type="button" class="raw-row" :aria-expanded="open.has(event.seq)" @click="toggle(event.seq)">
                    <code class="event-type" :class="tone(event)">{{ event.type }}</code>
                    <span class="c2 event-detail" :title="detail(event)">{{ detail(event) }}</span>
                </button>
            </li>
        </ul>
        <button v-if="older" type="button" class="btn small" @click="$emit('older')">Load older</button>
    </section>
</template>
