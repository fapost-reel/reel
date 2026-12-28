<script setup lang="ts">
import { computed } from 'vue'
import { duration } from '../format'
import type { Row } from '../route'
import { labelPlace } from '../timeline'
import Amount from './Amount.vue'
import NoData from './NoData.vue'
import Status from './Status.vue'

const props = defineProps<{ row: Row; selected: boolean; track: number }>()
defineEmits<{ choose: [] }>()

/** One line for all that is known of a stage outside. */
const said = (words: string) => [words, ...(props.row.more ?? [])].join(' · ')
const label = computed(() => {
    // With no bar the words stand where the track begins.
    if (props.row.label && !props.row.bars.length) return { kind: props.row.said.tone === 'wait' ? 'waiting' : '', side: 'after', at: { left: '0' } }
    const place = props.row.label ? labelPlace(props.row.bars, props.row.label, props.track) : null
    if (!place) return null
    const at = place.side === 'after' ? { left: place.at + '%' } : { right: 100 - place.at + '%' }
    return { kind: props.row.bars.at(-1)!.kind, side: place.side, at }
})
</script>

<template>
    <div class="row" :class="{ sub: row.attempt, on: selected, more: row.more?.length }" role="row">
        <span class="name" role="cell">
            <Status :said="row.said" wordless />
            <span v-if="row.attempt">Attempt {{ row.attempt.number }}</span>
            <button v-else type="button" class="row-button" :aria-current="selected ? 'true' : undefined" @click="$emit('choose')">
                {{ row.stage }}
            </button>
            <span v-if="row.note" class="tag">{{ row.note }}</span>
        </span>
        <span role="cell"><Amount v-if="row.tokens" :sum="row.tokens" narrow /></span>
        <span role="cell">
            <template v-if="row.ms !== null">{{ duration(row.ms) }}<span v-if="row.unknown" title="and no data for an attempt"> + ?</span></template>
            <NoData v-else-if="row.unknown" />
        </span>
        <span class="track" role="cell">
            <span class="sr">{{ said(row.words) }}</span>
            <span
                v-for="(b, i) in row.bars"
                :key="i"
                class="clip"
                :class="b.kind"
                :style="{ left: b.left + '%', width: b.width + '%' }"
                aria-hidden="true"
            />
            <span v-if="label" class="clip-label" :class="[label.kind, label.side]" :style="label.at" aria-hidden="true">{{ said(row.label) }}</span>
        </span>
    </div>
</template>
