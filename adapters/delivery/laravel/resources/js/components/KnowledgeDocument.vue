<script setup lang="ts">
import { computed } from 'vue'
import { files, kind, type Doc } from '../knowledge'
import NoData from './NoData.vue'
import TeamDiff from './TeamDiff.vue'

/** One document, whole, with what it binds and the file it links. */
// means is what the choice made means, chosen whether one is made. decided says that an earlier set
// has decided it, renewed that its text is another than the one that stood open.
const props = defineProps<{ doc: Doc; decided: boolean; means: string; chosen: boolean; renewed: boolean }>()
defineEmits<{ back: [] }>()

/** How many files of a glob stand open. */
const few = 4
/** Lines of one text by lines of the other, above which the two are not compared. */
const compared = 4_000_000

const changed = computed(() => props.doc.link && props.doc.state === 'changed' && props.doc.hadOld)
// The difference is a table of one text's lines by the other's, which holds the page up when large.
const long = computed(() => changed.value && props.doc.old.split('\n').length * props.doc.linked.split('\n').length > compared)

const whole = computed(() => {
    if (long.value) return 'Too long to compare line by line, so here is the whole file as it is now.'
    if (props.doc.state === 'unrecorded') return 'Nobody has approved a text of this file yet, so here is the whole file. Runs that start now are already given this text.'
    return 'git keeps the approved text no more, so here is the whole file. Runs that start now are already given this text.'
})
</script>

<!-- The documents' own words: interpolated only, never markup. -->
<template>
    <article class="know-doc">
        <button type="button" class="btn know-back" @click="$emit('back')">Back to the list</button>
        <header class="know-head">
            <h2 tabindex="-1">{{ doc.title }}</h2>
            <p class="know-kind"><span v-if="doc.type" class="tag">{{ kind(doc) }}</span><NoData v-else why="The document names no type" /><code class="c2">{{ doc.path }}</code></p>
        </header>
        <p v-if="renewed" class="know-note" role="status">It was changed since you opened it. This is its text now: read it again.</p>
        <p v-if="doc.why" class="know-note">{{ doc.why }}</p>
        <p v-if="doc.replaces && !doc.link" class="c2 know-note">
            It says that it replaces <code>{{ doc.replaces }}</code>. Accepting it does not retire that one: both stay in force.
        </p>
        <section class="know-binds" aria-label="What it binds">
            <h3>{{ doc.link ? 'It binds' : decided ? 'What you decided on binds' : 'If you accept it, it binds' }} {{ files(doc.total) }}</h3>
            <p class="c2 know-note">
                A stage that works on one of these files is given {{ doc.link ? 'the linked file' : 'this document' }} whole.<template v-if="doc.domains.length">
                Tasks of the domain {{ doc.domains.join(', ') }} are offered it too.</template>
            </p>
            <dl>
                <template v-for="b in doc.binds" :key="b.glob">
                    <dt><code>{{ b.glob }}</code></dt>
                    <dd v-if="!b.count" class="c2">No file matches this today.</dd>
                    <dd v-else>
                        <ul><li v-for="f in b.files.slice(0, few)" :key="f">{{ f }}</li></ul>
                        <details v-if="b.files.length > few">
                            <summary>{{ b.files.length - few }} more</summary>
                            <ul><li v-for="f in b.files.slice(few)" :key="f">{{ f }}</li></ul>
                        </details>
                        <p v-if="b.count > b.files.length" class="c2">{{ b.count - b.files.length }} more are not listed.</p>
                    </dd>
                </template>
            </dl>
        </section>
        <p v-if="!decided && means" class="c2 know-means" :class="{ chosen }">{{ means }}</p>
        <section v-if="doc.link" class="know-text">
            <template v-if="doc.state === 'missing'">
                <h3>{{ doc.source }}</h3>
                <p class="know-note">The file is not there any more.</p>
            </template>
            <template v-else-if="changed && !long">
                <h3>What changed in {{ doc.source }} since it was approved</h3>
                <p class="c2 know-note">Runs that start now are already given the new text.</p>
                <TeamDiff :old="doc.old" :new="doc.linked" />
                <details><summary>The whole file as it is now</summary><pre class="artifact-text whole">{{ doc.linked }}</pre></details>
            </template>
            <template v-else>
                <h3>{{ doc.source }}, word for word</h3>
                <p class="c2 know-note">{{ whole }}</p>
                <pre class="artifact-text whole">{{ doc.linked }}</pre>
            </template>
        </section>
        <template v-else>
            <section class="know-text">
                <h3>The document, word for word</h3>
                <pre class="artifact-text whole">{{ doc.text }}</pre>
            </section>
            <section v-if="doc.source" class="know-text">
                <h3>The file it links, {{ doc.source }}, word for word</h3>
                <p v-if="doc.state === 'missing'" class="know-note">The file is not there.</p>
                <pre v-else class="artifact-text whole">{{ doc.linked }}</pre>
            </section>
        </template>
    </article>
</template>
