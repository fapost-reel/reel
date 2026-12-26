<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ask, useAction } from '../actions'
import AppLayout from '../components/AppLayout.vue'
import CopyId from '../components/CopyId.vue'
import Icon from '../components/Icon.vue'
import Status from '../components/Status.vue'
import { forgeWords } from '../forge'
import { day } from '../format'
import { detail, merged, standing, type Read, type Task } from '../release'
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

/** The prefix of the tags that are this project's releases, where they have several; kept on the page alone. */
const prefix = ref<string | null>(null)
/** The one that the reading on the page was made for. */
const readFor = ref<string | null>(null)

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
    const of = prefix.value
    if (!live) {
        askedAt = Date.now()
        full++
    }
    let got: Read
    try {
        const query = [of === null ? '' : 'prefix=' + encodeURIComponent(of), live ? 'live=1' : ''].filter(Boolean).join('&')
        got = await ask<Read>(address.value + (query && '?' + query))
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
    read.value = got
    readFor.value = of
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

function choose(of: string) {
    prefix.value = of
    void load()
}

/** Tags of several prefixes, and the person has not said which are the releases. */
const undecided = computed(() => !!read.value?.prefixes.length && !read.value.prefixes.includes(readFor.value!))
const first = computed(() => !!read.value && !read.value.released && !undecided.value)
/** The tag of the last release; none where that one is not tagged yet. */
const tag = computed(() => (read.value!.untagged ? null : read.value!.tag))
const heading = computed(() => (tag.value ? 'The release after ' + tag.value.number : first.value ? 'The first release' : 'The next release'))
const since = computed(() => (tag.value ? tag.value.number : read.value!.released ? 'the last release' : 'the first commit'))

// A long list is folded until asked.
const all = ref({ changes: false, queue: false })
const changes = computed(() => (all.value.changes ? read.value!.changes : read.value!.changes.slice(0, 5)))
const queue = computed(() => (all.value.queue ? rest.value : rest.value.slice(0, 3)))
// What a plan waits for is chosen on the page until it is planned, and in the queue after.
const chosen = ref<string[]>([])
const plan = computed(() => read.value?.plan ?? null)
/** Whether the plan, or what is chosen for one, can still be changed. */
const open = computed(() => !!read.value && !read.value.queueError && !plan.value?.started && !plan.value?.left)
const picked = computed(() => chosen.value.map((id) => read.value!.queue.find((t) => t.id === id)).filter((t): t is Task => !!t))
const waits = computed(() => (plan.value ? plan.value.waits : picked.value))
const rest = computed(() => (plan.value ? read.value!.queue : read.value!.queue.filter((t) => !chosen.value.includes(t.id))))
const waitsSaid = computed(() => {
    if (!plan.value) return picked.value.length ? picked.value.length + ' chosen' : 'nothing chosen'
    if (!plan.value.chosen) return 'nothing chosen'
    return plan.value.waits.length === plan.value.chosen ? plan.value.chosen + ' chosen' : plan.value.waits.length + ' of ' + plan.value.chosen
})
const named = (ids: string[]) => (ids.length > 1 ? ids.slice(0, -1).join(', ') + ' and ' + ids.at(-1) : ids[0])

const { busy, refusal, post } = useAction()
/** What was pressed last: a task's row, or "" for the foot of the page; why it failed is said there. */
const pressed = ref('')
const dropping = ref(false)
function write(at: string, what: 'plan' | 'wait' | 'drop', data: Record<string, unknown>) {
    pressed.value = at
    dropping.value = false
    post('/projects/' + props.project.id + '/release/' + what, data, { onFinish: () => void load(true) })
}
const planned = () => write('', 'plan', { tasks: picked.value.map((t) => t.id) })
function add(id: string) {
    if (plan.value) write(id, 'wait', { task: id, wait: true, revision: read.value!.revision })
    else chosen.value = [...chosen.value, id]
}
function takeOut(id: string) {
    if (plan.value) write(id, 'wait', { task: id, wait: false, revision: read.value!.revision })
    else chosen.value = chosen.value.filter((one) => one !== id)
}
const drop = () => write('', 'drop', { task: plan.value!.task, revision: read.value!.revision })
/** Why a press at a row failed; said at the foot when the row is gone. */
const failedAt = (id: string) => (pressed.value === id ? refusal.value : '')
const atFoot = computed(() => (pressed.value && [...waits.value, ...rest.value.slice(0, queue.value.length)].some((t) => t.id === pressed.value) ? '' : refusal.value))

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
                    <div v-if="read.prefixes.length" class="rel-choice">
                        <p>Which tags are this project’s releases?</p>
                        <button v-for="p in read.prefixes" :key="p" type="button" class="btn small" :aria-pressed="p === prefix" @click="choose(p)">{{ p || 'No prefix' }}</button>
                    </div>
                    <p v-if="!undecided" class="c2">
                        <template v-if="first">The project has no release yet: no tag names a number. The notes of a first release tell what the project does, not every pull request.</template>
                        <template v-else>
                            <template v-if="tag">The last release is <b>{{ tag.number }}</b>, tagged <code>{{ tag.name }}</code> on {{ day(tag.at) }}.</template>
                            <template v-else-if="read.untagged">The last release is merged, as commit <code>{{ read.released.slice(0, 7) }}</code>, and not tagged yet; the last tag is <code>{{ read.tag!.name }}</code>.</template>
                            <template v-else>No tag names the number of the last release, which came with commit <code>{{ read.released.slice(0, 7) }}</code>.</template>
                            What is merged goes in by itself.<template v-if="!read.described"> What was merged between its notes and the release is not known.</template>
                        </template>
                        <template v-if="read.plan">{{ ' ' }}Planned as <code>{{ read.plan.task }}</code>.</template>
                    </p>
                </div>
                <p v-if="read.plan?.others.length" class="banner quiet">
                    <Icon name="pause" /><span class="banner-text">More than one release task is queued: also {{ read.plan.others.join(', ') }}.</span>
                </p>
                <section v-if="(plan && !plan.left) || (!plan && open)" aria-labelledby="rel-waits">
                    <h2 id="rel-waits" class="queue-head">Waits for <span class="c3">{{ waitsSaid }}</span></h2>
                    <p v-if="!waits.length" class="rel-line c2">{{ !plan ? 'Add tasks from the queue below, or plan the release with what is merged.' : plan.chosen ? 'Everything chosen is merged.' : 'The release waits for nothing.' }}</p>
                    <ul v-else>
                        <li v-for="t in waits" :key="t.id" class="rel-row">
                            <div class="what"><b>{{ t.title || t.id }}</b><code>{{ t.id }}</code><CopyId :id="t.id" /></div>
                            <Status :said="standing(t)" />
                            <span class="why c2">{{ detail(t) }}</span>
                            <button v-if="open" type="button" class="btn small" :disabled="busy" @click="takeOut(t.id)">Take out</button>
                            <p v-if="failedAt(t.id)" class="rel-refused" role="alert">{{ failedAt(t.id) }}</p>
                        </li>
                    </ul>
                </section>
                <section v-if="read.commit && !undecided" aria-labelledby="rel-in">
                    <h2 id="rel-in" class="queue-head">Already in, since {{ since }} <span class="c3">{{ read.changes.length }}</span></h2>
                    <p v-if="!read.changes.length" class="rel-line c2">Nothing is merged since {{ since }}.</p>
                    <ul v-else>
                        <li v-for="c in changes" :key="c.commit" class="rel-row">
                            <div class="what"><b>{{ c.title }}</b><template v-if="c.task"><code>{{ c.task }}</code><CopyId :id="c.task" :key="c.task" /></template><span v-else class="c3">no task</span></div>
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
                    <h2 id="rel-queue" class="queue-head">In the queue <span class="c3">{{ rest.length }}</span> <span class="c2 queue-note">The order is set on the page Queue.</span></h2>
                    <p v-if="!rest.length" class="rel-line c2">The queue holds nothing else.</p>
                    <ul v-else>
                        <li v-for="t in queue" :key="t.id" class="rel-row">
                            <div class="what"><b>{{ t.title || t.id }}</b><code>{{ t.id }}</code><CopyId :id="t.id" /></div>
                            <Status :said="standing(t)" />
                            <span class="why c2">{{ detail(t) }}</span>
                            <button v-if="open" type="button" class="btn small" :disabled="busy" @click="add(t.id)">Add</button>
                            <p v-if="failedAt(t.id)" class="rel-refused" role="alert">{{ failedAt(t.id) }}</p>
                        </li>
                    </ul>
                    <p v-if="queue.length < rest.length" class="rel-line"><button type="button" class="btn small ghost" @click="all.queue = true">Show {{ rest.length - queue.length }} more</button></p>
                </section>
            </template>
        </div>
        <template v-if="read && !read.queueError" #dock>
            <div class="rel-bar">
                <template v-if="!plan">
                    <p><template v-if="picked.length">{{ picked.length === 1 ? '1 task' : picked.length + ' tasks' }} chosen. </template>Planning files one task, <code>{{ read.next }}</code><template v-if="picked.length">, that waits for {{ picked.length === 1 ? 'it' : 'them' }} in the queue.</template><template v-else>. The autopilot never takes it.</template></p>
                    <button type="button" class="btn primary" :disabled="busy" @click="planned">Plan the release</button>
                </template>
                <p v-else-if="plan.started"><code>{{ plan.task }}</code> was started in Jig: finish it there.</p>
                <template v-else>
                    <p v-if="dropping">Drop <code>{{ plan.task }}</code>? It is given up in Jig and leaves the queue.</p>
                    <p v-else-if="plan.left"><code>{{ plan.task }}</code> is out of the queue and not given up in Jig. Drop the plan to finish.</p>
                    <p v-else-if="plan.waits.length"><b>The release waits for {{ named(plan.waits.map((t) => t.id)) }}.</b> Take {{ plan.waits.length === 1 ? 'it' : 'them' }} out to release without {{ plan.waits.length === 1 ? 'it' : 'them' }}.</p>
                    <p v-else><b>Everything is in.</b></p>
                    <span v-if="dropping" class="rel-ask" @keydown.escape="dropping = false">
                        <button type="button" class="btn danger" :disabled="busy" @click="drop">Drop the plan</button>
                        <button type="button" class="btn ghost" @click="dropping = false">Keep it</button>
                    </span>
                    <button v-else type="button" class="btn" :disabled="busy" @click="dropping = true">Drop the plan</button>
                </template>
                <p v-if="atFoot" class="rel-refused" role="alert">{{ atFoot }}</p>
            </div>
        </template>
    </AppLayout>
</template>
