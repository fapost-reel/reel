<script setup lang="ts">
import { computed, nextTick, ref } from 'vue'
import { files, kinds, link, shelves, stands, type Drafts, type Kept } from '../knowledge'
import { body, parts } from '../prose'
import Icon from './Icon.vue'
import Prose from './Prose.vue'
import '../../css/run.css'

/** The knowledge in force: the tree of its documents and the one that is read. */
// drafts are the edits begun, editing the path of the document whose text stands open in the slot.
const props = defineProps<{ docs: Kept[]; drafts: Drafts; editing: string }>()
/** To the other tab, where a linked file that changed is decided. */
defineEmits<{ decide: [] }>()

const few = 4
/** A longer shelf begins folded, for it would push the others out of sight. */
const shelf = 15
const sought = ref('')
const found = computed(() => {
    const words = sought.value.toLowerCase().split(/\s+/).filter(Boolean)
    if (!words.length) return props.docs
    return props.docs.filter((d) => {
        const all = (d.title + '\n' + d.path + '\n' + d.text + '\n' + d.linked).toLowerCase()
        return words.every((w) => all.includes(w))
    })
})
const shelved = computed(() => shelves(found.value))

const current = ref(props.editing)
/** On a narrow screen the document stands in the place of the list. */
const reading = ref(false)
const doc = computed(() => props.docs.find((d) => d.path === current.value) ?? props.docs[0])
/** The first heading is the title above it. */
const told = computed(() => {
    const all = parts(body(doc.value!.text))
    return all[0]?.kind === 'heading' && all[0].level === 1 ? all.slice(1) : all
})
const linked = computed(() => (/\.(md|markdown)$/i.test(doc.value!.source) ? parts(body(doc.value!.linked)) : null))

/** What the tree says of an edit of a document. */
function mark(d: Kept): string {
    const draft = props.drafts[d.path]
    if (d.held && stands(draft ?? { shown: d.shown, again: '' }, d) === 'held') return 'Edited, not merged'
    return draft ? 'Edited, not sent' : ''
}

const page = ref<HTMLElement>()
async function show(path: string) {
    current.value = path
    reading.value = true
    await nextTick()
    // Beside the list the document scrolls, on a narrow screen the page does.
    for (const at of document.querySelectorAll('.content, .know-doc')) at.scrollTop = 0
    page.value?.querySelector<HTMLElement>('h2')?.focus({ preventScroll: true })
}
async function back() {
    reading.value = false
    await nextTick()
    page.value?.querySelector<HTMLElement>('.arts-item[aria-pressed="true"]')?.focus()
}

/** Another document in force opens here, a web address in the browser; anything else is only words. */
function leads(to: string): (() => void) | string | undefined {
    if (link(to)) return to
    const path = to.split('#')[0]!
    if (!path || /^[a-z][a-z0-9+.-]*:/i.test(path)) return undefined
    const from = doc.value!.path.split('/').slice(0, -1)
    for (const step of path.split('/')) {
        if (step === '..') from.pop()
        else if (step !== '.') from.push(step)
    }
    const at = props.docs.find((d) => d.path === from.join('/'))
    return at && (() => void show(at.path))
}
</script>

<!-- The documents' own words: interpolated only, never markup. -->
<template>
    <div ref="page" class="know-kept" :class="{ reading }">
        <nav class="know-tree" aria-label="Knowledge in force">
            <input v-model="sought" type="search" class="field" name="search" placeholder="Find in the knowledge" aria-label="Find in the knowledge" autocomplete="off" />
            <ul v-if="shelved.top.length">
                <li v-for="d in shelved.top" :key="d.path"><button type="button" class="arts-item" :aria-pressed="d === doc" @click="show(d.path)">{{ d.title }} <span v-if="mark(d)" class="c3">{{ mark(d) }}</span></button></li>
            </ul>
            <details v-for="s in shelved.shelves" :key="s.name" class="arts-branch" :open="!!sought.trim() || s.docs.length <= shelf">
                <summary><Icon name="chevron" />{{ s.name }} <span class="c3">{{ s.docs.length }}</span></summary>
                <ul>
                    <li v-for="d in s.docs" :key="d.path"><button type="button" class="arts-item" :aria-pressed="d === doc" :title="d.path" @click="show(d.path)">{{ d.title }} <span v-if="mark(d)" class="c3">{{ mark(d) }}</span></button></li>
                </ul>
            </details>
            <p v-if="!found.length" class="c2 know-none" role="status">Nothing holds these words.</p>
        </nav>
        <article v-if="doc" class="know-doc">
            <button type="button" class="btn know-back" @click="back">Back to the list</button>
            <header class="know-head">
                <h2 tabindex="-1">{{ doc.title }}</h2>
                <p class="know-kind"><span v-if="doc.type" class="tag">{{ kinds[doc.type] ?? doc.type }}</span><code class="c2">{{ doc.path }}</code></p>
            </header>
            <slot :doc="doc" />
            <details v-if="doc.binds.length" class="know-binds">
                <summary>A stage that works on {{ doc.total === 1 ? 'one file' : 'one of ' + files(doc.total) }} is given it whole</summary>
                <dl>
                    <template v-for="b in doc.binds" :key="b.glob">
                        <dt><code>{{ b.glob }}</code></dt>
                        <dd v-if="!b.count" class="c2">No file matches this today.</dd>
                        <dd v-else>
                            <ul><li v-for="f in b.files.slice(0, few)" :key="f">{{ f }}</li></ul>
                            <p v-if="b.count > few" class="c2">and {{ b.count - few }} more</p>
                        </dd>
                    </template>
                </dl>
            </details>
            <div v-if="editing !== doc.path" class="prose"><Prose :parts="told" :under="2" :leads="leads" /></div>
            <section v-if="doc.source" class="know-text">
                <h3>The file it links, {{ doc.source }}</h3>
                <p v-if="doc.state === 'missing'" class="know-note">The file is not there any more.</p>
                <p v-else-if="doc.state === 'changed' || doc.state === 'unrecorded'" class="know-note">Nobody has approved this text of it yet. <button type="button" class="prose-link" @click="$emit('decide')">Decide on it</button></p>
                <div v-if="linked" class="prose"><Prose :parts="linked" :under="3" :leads="() => undefined" /></div>
                <pre v-else-if="doc.state !== 'missing'" class="artifact-text whole">{{ doc.linked }}</pre>
            </section>
        </article>
    </div>
</template>
