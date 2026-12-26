<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ask } from '../actions'
import AppLayout from '../components/AppLayout.vue'
import Icon from '../components/Icon.vue'
import Status from '../components/Status.vue'
import { forgeWords } from '../forge'
import { day } from '../format'
import { detail, merged, standing, type Read } from '../release'
import { frameProps, useLive } from '../socket'
import type { Frame } from '../types'
import '../../css/queue.css'
import '../../css/release.css'

const props = defineProps<Frame>()

const forge = computed(() => forgeWords(props.forge))
const address = computed(() => '/projects/' + props.project.id + '/release/read')
const connection = useLive({ project: props.project.id, run: () => '', request: () => ({ only: [...frameProps] }) })

/** The reading on the page; null before the first. */
const read = ref<Read | null>(null)
/** Why the last reading brought nothing. */
const failed = ref('')

/** The window's focus asks git and the forge again no sooner than this; before it, the tasks' files alone. */
const freshFor = 30_000

let asked = 0
let askedAt = 0
/** The readings of the main branch that have not come yet. */
let full = 0
/** live reads the tasks' files and the records over the main branch as it was last read. */
async function load(live = false) {
    // A reading under way reads the tasks too, and a later number would throw its answer away. With
    // nothing read yet, a live message would ask git and the forge at every step of a run.
    if (live && (full || !read.value)) return
    const mine = ++asked
    if (!live) {
        askedAt = Date.now()
        full++
    }
    let got: Read
    try {
        got = await ask<Read>(address.value + (live ? '?live=1' : ''))
    } catch {
        if (mine === asked) failed.value = 'Reel does not answer, so the release could not be read.'
        return
    } finally {
        if (!live) full--
    }
    if (mine !== asked) return
    // What a full reading could not do stands until the next one.
    if (!live || got.error) failed.value = got.error
    if (got.error) return
    // A reading of the tasks alone says nothing of the forge, so what was said of it stands.
    if (live && read.value?.stale) got = { ...got, stale: true, why: read.value.why }
    read.value = got
}

// The tasks moved: the frame is read again at every live message.
watch(() => props.now, () => void load(true))
let lost = false
watch(connection, (now) => {
    if (now === 'reconnecting' || now === 'restarted') lost = true
    else if (now === 'live' && lost) {
        lost = false
        void load()
    }
})
// Jig writes no event, so its files are read again when the person comes back.
const focused = () => void load(Date.now() - askedAt < freshFor)
onMounted(() => {
    window.addEventListener('focus', focused)
    void load()
})
onBeforeUnmount(() => window.removeEventListener('focus', focused))

const first = computed(() => !!read.value && !read.value.released && !read.value.prefixes.length)
const heading = computed(() => (read.value!.tag ? 'The release after ' + read.value!.tag.number : first.value ? 'The first release' : 'The next release'))
const since = computed(() => (read.value!.tag ? read.value!.tag.number : read.value!.released ? 'the last release' : 'the first commit'))

// A long list is folded until asked.
const all = ref({ changes: false, queue: false })
const changes = computed(() => (all.value.changes ? read.value!.changes : read.value!.changes.slice(0, 5)))
const queue = computed(() => (all.value.queue ? read.value!.queue : read.value!.queue.slice(0, 3)))
const request = (n: number) => (n ? forge.value.Request + ' ' + forge.value.sigil + n : '')
</script>

<template>
    <AppLayout :frame="$props" :connection="connection" section="release">
        <template #title><h1>Release</h1></template>
        <div class="release">
            <div v-if="failed" class="banner fails" role="alert">
                <Icon name="failed" class="tone-fail" /><span class="banner-text">{{ failed }}</span>
                <button type="button" class="btn small" @click="load()">Try again</button>
            </div>
            <p v-if="!read" class="empty" role="status"><template v-if="!failed">Reading the main branch</template></p>
            <template v-else>
                <div v-if="read.why" class="banner quiet" role="status">
                    <Icon name="pause" />
                    <span class="banner-text"><b>{{ read.stale ? 'This is the main branch as it was last seen.' : 'The main branch was not read.' }}</b> {{ read.why }}</span>
                    <button type="button" class="btn small" @click="load()">Try again</button>
                </div>
                <div v-if="read.commit" class="rel-head">
                    <h2>{{ heading }}</h2>
                    <p class="c2">
                        <template v-if="read.prefixes.length">Tags of several prefixes name numbers ({{ read.prefixes.join(', ') }}), so Reel cannot tell which release was the last one.</template>
                        <template v-else-if="first">The project has no release yet: no tag names a number. The notes of a first release tell what the project does, not every pull request.</template>
                        <template v-else>
                            <template v-if="read.tag">The last release is <b>{{ read.tag.number }}</b>, tagged <code>{{ read.tag.name }}</code> on {{ day(read.tag.at) }}.</template>
                            <template v-else>No tag names the number of the last release, which came with commit <code>{{ read.released.slice(0, 7) }}</code>.</template>
                            What is merged goes in by itself.<template v-if="!read.described"> What was merged between its notes and the release is not known.</template>
                        </template>
                        <template v-if="read.plan">{{ ' ' }}Planned as <code>{{ read.plan.task }}</code>.</template>
                    </p>
                </div>
                <p v-if="read.plan?.others.length" class="banner quiet">
                    <Icon name="pause" /><span class="banner-text">More than one release task is queued: also {{ read.plan.others.join(', ') }}.</span>
                </p>
                <section v-if="read.plan" aria-labelledby="rel-waits">
                    <h2 id="rel-waits" class="queue-head">Waits for <span class="c3">{{ !read.plan.chosen ? 'nothing chosen' : read.plan.waits.length === read.plan.chosen ? read.plan.chosen + ' chosen' : read.plan.waits.length + ' of ' + read.plan.chosen }}</span></h2>
                    <p v-if="!read.plan.waits.length" class="rel-line c2">{{ read.plan.chosen ? 'Everything chosen is merged.' : 'The release waits for nothing.' }}</p>
                    <ul v-else>
                        <li v-for="t in read.plan.waits" :key="t.id" class="rel-row">
                            <div class="what"><b>{{ t.title || t.id }}</b><code>{{ t.id }}</code></div>
                            <Status :said="standing(t)" />
                            <span class="why c2">{{ detail(t) }}</span>
                        </li>
                    </ul>
                </section>
                <section v-if="read.commit && !read.prefixes.length" aria-labelledby="rel-in">
                    <h2 id="rel-in" class="queue-head">Already in, since {{ since }} <span class="c3">{{ read.changes.length }}</span></h2>
                    <p v-if="!read.changes.length" class="rel-line c2">Nothing is merged since {{ since }}.</p>
                    <ul v-else>
                        <li v-for="c in changes" :key="c.commit" class="rel-row">
                            <div class="what"><b>{{ c.title }}</b><code v-if="c.task">{{ c.task }}</code><span v-else class="c3">no task</span></div>
                            <Status :said="merged" />
                            <span class="why c2">{{ request(c.request) }}</span>
                            <span class="n c3">{{ day(c.at) }}</span>
                        </li>
                    </ul>
                    <p v-if="changes.length < read.changes.length" class="rel-line"><button type="button" class="btn small ghost" @click="all.changes = true">Show {{ read.changes.length - changes.length }} more</button></p>
                </section>
                <p v-if="read.queueError" class="banner fails" role="alert">
                    <Icon name="failed" class="tone-fail" /><span class="banner-text">{{ read.queueError }}</span>
                </p>
                <section v-else aria-labelledby="rel-queue">
                    <h2 id="rel-queue" class="queue-head">In the queue <span class="c3">{{ read.queue.length }}</span> <span class="c2 queue-note">The order is set on the page Queue.</span></h2>
                    <p v-if="!read.queue.length" class="rel-line c2">The queue holds nothing else.</p>
                    <ul v-else>
                        <li v-for="t in queue" :key="t.id" class="rel-row">
                            <div class="what"><b>{{ t.title || t.id }}</b><code>{{ t.id }}</code></div>
                            <Status :said="standing(t)" />
                            <span class="why c2">{{ detail(t) }}</span>
                        </li>
                    </ul>
                    <p v-if="queue.length < read.queue.length" class="rel-line"><button type="button" class="btn small ghost" @click="all.queue = true">Show {{ read.queue.length - queue.length }} more</button></p>
                </section>
            </template>
        </div>
    </AppLayout>
</template>
