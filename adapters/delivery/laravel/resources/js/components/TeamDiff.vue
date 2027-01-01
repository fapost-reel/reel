<script setup lang="ts">
import { computed } from 'vue'
import { diff, ready } from '../diff'

/** The lines a change adds and removes, with what stands around them; the whole of a new file. */
// Of two versions, or of a patch that git made.
const props = defineProps<{ old: string; new: string; patch?: undefined } | { patch: string; old?: undefined; new?: undefined }>()

const lines = computed(() => (props.patch === undefined ? diff(props.old ?? '', props.new ?? '') : ready(props.patch)))
const marks = { same: ' ', add: '+', del: '−', gap: '⋯' }
const words = { same: '', add: 'Added: ', del: 'Removed: ', gap: 'Unchanged lines left out' }
</script>

<!-- The file's own words: interpolated only, never markup. -->
<template>
    <ol class="diff" aria-label="Changed lines">
        <li v-for="(line, at) in lines" :key="at" :class="line.kind">
            <span class="diff-mark" aria-hidden="true">{{ marks[line.kind] }}</span>
            <span class="sr">{{ words[line.kind] }}</span>
            <code>{{ line.text }}</code>
            <span v-if="line.open" class="c3">no line break at the end</span>
        </li>
    </ol>
</template>
