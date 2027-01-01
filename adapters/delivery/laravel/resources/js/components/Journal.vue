<script setup lang="ts">
import { computed } from 'vue'
import { useForge } from '../forge'
import { duration, time } from '../format'
import { entries, type Entry } from '../journal'
import type { Intervention, JournalEvent, Outside, Stage } from '../types'
import Icon from './Icon.vue'
import JournalParts from './JournalParts.vue'
import NoData from './NoData.vue'

const props = defineProps<{
    events: JournalEvent[]
    stages: Stage[]
    older: boolean
    live: boolean
    history: Intervention[]
    outside?: Outside[]
    root: string
    repairs: number
    resolves?: boolean
    /** The server's time as the page holds it, for what still goes on. */
    now: number
}>()
defineEmits<{ older: [] }>()

const forge = useForge()
// The clock ticks each second and is read by the template alone, so the records are not grouped again for it.
const list = computed(() =>
    entries(props.events, { stages: props.stages, outside: props.outside, history: props.history, root: props.root, repairs: props.repairs, forge: forge.value, resolves: props.resolves }),
)

const passed = (from: number, to: number | null) => duration(Math.max(0, (to ?? props.now) - from))
const elapsed = (note: NonNullable<Entry['note']>) => (note.since === undefined ? '' : ', ' + passed(note.since, null) + (note.ago ? ' ago' : ''))
</script>

<template>
    <section class="journal" aria-label="Journal">
        <h2>Journal <span v-if="live" class="tone-run">Live</span> <slot name="switch" /></h2>
        <p v-if="events.length === 0" class="c2">No events yet.</p>
        <ol v-else class="told-list">
            <li v-for="entry in list" :key="entry.key">
                <!-- A stage stays one element for its whole life, so that what was unfolded stays unfolded. -->
                <component :is="entry.key.startsWith('n:') ? 'details' : 'div'" class="told">
                    <component :is="entry.key.startsWith('n:') ? 'summary' : 'div'" class="told-head">
                        <time class="c3" :datetime="entry.at">{{ time(entry.at) }}</time>
                        <Icon :name="entry.icon" :class="'tone-' + entry.tone" />
                        <span class="told-text">
                            <span :class="entry.tone === 'fail' || entry.tone === 'wait' ? 'told-loud' : ''"><JournalParts :parts="entry.parts" /></span>
                            <span v-if="entry.note" class="c2 told-note"><JournalParts :parts="entry.note.parts" />{{ elapsed(entry.note) }}</span>
                            <span v-if="entry.folded && entry.lines.length" class="c3 told-folded"><Icon name="chevron" />{{ entry.folded }}</span>
                        </span>
                        <span class="c3 told-took">
                            <NoData v-if="entry.took === 'nodata'" why="Reel recorded no time of this stage" />
                            <template v-else-if="entry.took">{{ passed(entry.took.from, entry.took.to) }}</template>
                        </span>
                    </component>
                    <ol v-if="entry.lines.length" class="told-lines">
                        <li v-for="line in entry.lines" :key="line.key">
                            <time class="c3" :datetime="line.at">{{ time(line.at) }}</time>
                            <details v-if="line.whole" class="told-long">
                                <summary><span class="told-begin"><JournalParts :parts="line.parts" /></span><span class="c3 told-less">Fold</span></summary>
                                <span class="told-whole"><JournalParts :parts="line.whole" /></span>
                            </details>
                            <span v-else><JournalParts :parts="line.parts" /></span>
                            <span class="c3 told-took">{{ line.took === undefined ? '' : duration(line.took) }}</span>
                        </li>
                    </ol>
                </component>
            </li>
        </ol>
        <button v-if="older" type="button" class="btn small" @click="$emit('older')">Load older</button>
    </section>
</template>
