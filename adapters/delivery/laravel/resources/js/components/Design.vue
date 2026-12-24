<script setup lang="ts">
import { ref } from 'vue'
import { jumpTo } from '../gate'
import type { DocumentKind, Gate, GateDocument } from '../types'

/** The documents a run waits with, each whole; after an answer, what changed since it. */
defineProps<{ gate: Gate }>()

const names: Record<DocumentKind, string> = { specification: 'Specification', alternatives: 'Alternatives', design: 'Design' }
/** The documents the person opened whole after an answer. */
const opened = ref<Partial<Record<DocumentKind, boolean>>>({})

const unchanged = (d: GateDocument) => !!d.changes && !d.changes.changed.length && !d.changes.gone.length
const title = (d: GateDocument) => names[d.kind] + (d.changes ? (unchanged(d) ? ', not changed' : ', changed') + ' since your answer' : '')
function toggle(d: GateDocument) {
    if (!opened.value[d.kind]) return 'Show the whole ' + d.kind
    return unchanged(d) ? 'Hide the ' + d.kind : 'Show what changed'
}
</script>

<!-- The documents hold the agent's words: interpolated only, never markup. -->
<template>
    <nav v-if="gate.documents.length > 1" class="gate-jumps actions" aria-label="Jump to">
        <button v-for="d in gate.documents" :key="d.kind" type="button" class="btn" @click="jumpTo('document-' + d.kind)">{{ names[d.kind] }}</button>
        <button type="button" class="btn" @click="jumpTo('decision')">Decision</button>
    </nav>
    <section v-for="d in gate.documents" :id="'document-' + d.kind" :key="d.kind" class="design" tabindex="-1" :aria-labelledby="d.kind + '-title'">
        <div class="design-head">
            <h2 :id="d.kind + '-title'">{{ title(d) }}</h2>
            <button v-if="d.changes" type="button" class="btn" @click="opened[d.kind] = !opened[d.kind]">{{ toggle(d) }}</button>
        </div>
        <pre v-if="!d.changes || opened[d.kind]" class="artifact-text whole">{{ d.text }}</pre>
        <template v-else-if="!unchanged(d)">
            <pre v-for="(section, i) in d.changes.changed" :key="i" class="artifact-text whole">{{ section.text }}</pre>
            <p v-if="d.changes.same.length" class="c2">Not changed: {{ d.changes.same.join(', ') }}</p>
            <p v-if="d.changes.gone.length" class="c2">Removed: {{ d.changes.gone.join(', ') }}</p>
        </template>
    </section>
</template>
