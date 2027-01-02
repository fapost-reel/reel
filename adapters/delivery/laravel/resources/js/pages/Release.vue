<script setup lang="ts">
import { whyUntrusted } from '../trust'
import { Link } from '@inertiajs/vue3'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ask, useAction } from '../actions'
import AppLayout from '../components/AppLayout.vue'
import CopyId from '../components/CopyId.vue'
import Icon from '../components/Icon.vue'
import NoData from '../components/NoData.vue'
import ReleaseChoices from '../components/ReleaseChoices.vue'
import ReleaseSteps from '../components/ReleaseSteps.vue'
import ReleaseWay from '../components/ReleaseWay.vue'
import Status from '../components/Status.vue'
import { forgeWords } from '../forge'
import { day } from '../format'
import { detail, merged, notes, numberQuestion, standing, steps, movedOn, stateOf, wayOut, type Choice, type Read, type Start, type Task } from '../release'
import { frameProps, useLive } from '../socket'
import { stopSentences } from '../stops'
import type { Frame, Preview } from '../types'
import '../../css/detail.css'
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
/** How many of them have come, after each of which what holds a start is asked anew. */
const fullReads = ref(0)
/** What of the run a change of makes the branch worth reading again. */
const runSaid = (of: Read | null) => (of?.run ? [of.run.id, of.run.status, of.run.need, of.run.left, of.run.merged].join(' ') : '')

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
    const was = runSaid(read.value)
    read.value = got
    readFor.value = of
    if (!live) fullReads.value++
    // A live reading keeps the branch as it was: a run that has moved is judged against it anew.
    if (live && runSaid(got) !== was) void load()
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
const first = computed(() => !!read.value && !read.value.released && !read.value.recorded && !read.value.tag && !undecided.value)
/** The tag of the last release; none where that one is not tagged yet. */
const tag = computed(() => (read.value!.untagged ? null : read.value!.tag))
const heading = computed(() => (tag.value ? 'The release after ' + tag.value.number : first.value ? 'The first release' : 'The next release'))
const since = computed(() => (tag.value ? tag.value.number : read.value!.released || read.value!.recorded ? 'the last release' : 'the first commit'))

// A long list is folded until asked.
const all = ref({ changes: false, queue: false, inIt: false })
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
/** With nothing to wait for the plan is only the release's name in the queue: it is filed and prepared by one press. */
const straight = computed(() => !plan.value && !picked.value.length && !cannot.value && !!read.value?.changes.length)
function planAndPrepare() {
    pressed.value = ''
    let filed = false
    post('/projects/' + props.project.id + '/release/plan', { tasks: [] }, {
        onSuccess: () => (filed = true),
        onFinish: () => void load(true).then(() => filed && prepare()),
    })
}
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

// The run that prepares the release, and what is asked of the person while it does.
const state = computed(() => (read.value ? stateOf(read.value) : 'plan'))
const run = computed(() => (state.value === 'plan' ? null : read.value!.run))
/** The notes of the run no longer tell all that is merged. */
const moved = computed(() => !!run.value && !run.value.merged && movedOn(read.value!) && (state.value === 'moved' || state.value === 'ended'))
const runAddress = computed(() => '/projects/' + props.project.id + '/runs/' + run.value!.id)
/** A press names the stop it was made at, so that it does nothing to a run that has moved on. */
const at = computed(() => ({ node: run.value!.node, stop: run.value!.stop }))
const unfinished = computed(() => !!run.value && !['completed', 'failed'].includes(run.value.status))
const unread = computed(() => !read.value!.commit || read.value!.stale || !!read.value!.why)
const short = (commit: string) => commit.slice(0, 7)

/** Why a release cannot be prepared, "" where the branch and the level let it. Tasks it waits for say so themselves. */
const cannot = computed(() => {
    if (whyUntrusted(props.project.trust)) return whyUntrusted(props.project.trust)
    if (unread.value) return 'The main branch was not read, so nothing can be prepared.'
    if (undecided.value) return 'Say which tags are this project’s releases.'
    return ''
})

/** The commit a first release counts from, "" for all of the branch. */
const from = ref('')
/** The same while the release is the first: the page may stand open until it is out. */
const countsFrom = computed(() => (first.value ? from.value.trim() : ''))

/** What a press that starts the release would meet, as last answered; an older answer stands until
 * a newer one comes. */
const start = ref<Start | null>(null)
/** The last asking brought no answer: the press asks by itself. */
const silent = ref(false)
/** Whether a press that starts a release is on the page. */
const startable = computed(() => {
    if (!read.value || undecided.value) return false
    if (run.value) return state.value === 'ended' && !!plan.value && !plan.value.left && !run.value.unknown
    if (plan.value) return !plan.value.started && !plan.value.left && !plan.value.waits.length
    return !picked.value.length && !unread.value && !!read.value.changes.length
})
let askedStart = 0
/** The prefix the answer on the page was asked for: of another one it says nothing. */
let startFor: string | null = null
const answers = ref<Record<string, string>>({})
async function askStart() {
    const mine = ++askedStart
    const of = readFor.value
    if (of !== startFor) {
        startFor = of
        start.value = null
        answers.value = {}
    }
    silent.value = false
    let got: Start
    try {
        const query = new URLSearchParams({ ...(of !== null && { prefix: of }), ...(countsFrom.value && { from: countsFrom.value }) }).toString()
        got = await ask<Start>('/projects/' + props.project.id + '/release/start' + (query && '?' + query))
    } catch {
        if (mine !== askedStart) return
        silent.value = true
        if (start.value) start.value = { ...start.value, why: '' }
        return
    }
    if (mine === askedStart) start.value = got
}
watch(
    () => (startable.value ? fullReads.value + ' ' + readFor.value + ' ' + countsFrom.value : ''),
    (now) => {
        if (now) void askStart()
    },
    { immediate: true },
)
const why = computed(() => (startable.value ? (start.value?.why ?? '') : ''))
/** Nothing is known yet of what holds the start, so its button waits. */
const checking = computed(() => startable.value && !start.value && !silent.value)
const choices = computed(() => (startable.value && !why.value ? (start.value?.choices ?? []) : []))
/** The answer to each choice: the one picked while it is offered, else the recommended one. */
const answered = (choices: Choice[], picked: Record<string, string>) =>
    Object.fromEntries(choices.map((c) => [c.id, c.options.some((o) => o.value === picked[c.id]) ? picked[c.id]! : c.recommended]))
const chosenAnswers = computed(() => answered(start.value?.choices ?? [], answers.value))
const pick = (id: string, value: string) => (answers.value = { ...answers.value, [id]: value })
const settings = computed(() => '/projects/' + props.project.id + '/settings')

function prepare() {
    pressed.value = ''
    post('/projects/' + props.project.id + '/release/prepare', { prefix: prefix.value, from: countsFrom.value, answers: chosenAnswers.value }, { onFinish: () => void load() })
}

/** What stopped the run, in the words the run's own page uses. */
const stopSaid = computed(() => {
    const { need = '', stage, reason = '' } = run.value ?? {}
    // A stage that goes round in circles has attempts left, and its reason says so.
    const said = need === 'attempts' && /^going in circles: /i.test(reason) ? '' : (stopSentences(stage || 'this stage') as Record<string, string>)[need]
    if (said?.startsWith('The run ')) return said
    return said ? 'The run stopped: ' + said.charAt(0).toLowerCase() + said.slice(1) : 'The run waits for you.'
})
const stopWay = computed(() =>
    run.value?.need === 'attempts' || run.value?.need === 'access' ? 'On the run’s page you can start the stage again or read what it did.' : 'The run’s page says what can be done.',
)

/** The number: the option picked, or the person's own words. */
const number = computed(() => run.value?.questions.find((q) => q.id === numberQuestion))
const picked_ = ref('')
const own = ref('')
/** The rules Reel found are being corrected in place of the number. */
const correcting = ref(false)
watch(
    () => (run.value ? run.value.id + ' ' + run.value.stop : ''),
    () => {
        correcting.value = false
        picked_.value = number.value?.recommended ?? ''
        own.value = ''
    },
    { immediate: true },
)
const choice = computed(() => own.value.trim() || picked_.value)

/** The ready answers to each line of those rules, the one in force as recommended; null until they come. */
const rules = ref<{ why: string; choices: Choice[] } | null>(null)
const corrections = ref<Record<string, string>>({})
const corrected = computed(() => answered(rules.value?.choices ?? [], corrections.value))
const differs = computed(() => !!rules.value?.choices.some((c) => corrected.value[c.id] !== c.recommended))
let askedRules = 0
async function askRules() {
    const mine = ++askedRules
    rules.value = null
    let got: { why: string; choices: Choice[] }
    try {
        got = await ask('/projects/' + props.project.id + '/release/rules?run=' + encodeURIComponent(run.value!.id))
    } catch {
        got = { why: 'Reel does not answer, so the rules cannot be changed now. Reload the page.', choices: [] }
    }
    if (mine === askedRules) rules.value = got
}
function correct() {
    refusal.value = ''
    cancelling.value = false
    corrections.value = {}
    correcting.value = true
    void askRules()
}
function keepRules() {
    refusal.value = ''
    correcting.value = false
}

/** What a yes would send, as the run's own page asks it. */
type Looked = Pick<Preview, 'error' | 'changes' | 'digest' | 'merges'>
const preview = ref<Looked | null>(null)
const shownAt = computed(() => (state.value === 'ready' ? run.value!.id + ' ' + run.value!.node + ' ' + run.value!.stop : ''))
async function look() {
    const of = shownAt.value
    preview.value = null
    if (!of) return
    let got: Looked
    try {
        got = await ask<Preview>(runAddress.value + '/preview')
    } catch {
        got = { error: 'Reel does not answer, so what would be sent cannot be shown.', changes: [], digest: '' }
    }
    if (of === shownAt.value) preview.value = got
}
watch(shownAt, () => void look(), { immediate: true })

function press(path: string, data: Record<string, unknown>) {
    pressed.value = ''
    cancelling.value = false
    // Also after a refusal: it may be for what the branch holds by now.
    post(path, data, { onFinish: () => void load() })
}
const answerNumber = () => press(runAddress.value + '/answer', { ...at.value, answers: [{ id: numberQuestion, choice: choice.value }] })
const send = () => press(runAddress.value + '/send', { ...at.value, digest: preview.value!.digest, merge: !!preview.value!.merges })
/** After a refusal the answers are asked anew: it may be for what the branch holds by now. */
const startAgain = () =>
    post('/projects/' + props.project.id + '/release/correct', { run: run.value!.id, ...at.value, answers: corrected.value }, {
        onFinish: () => {
            if (refusal.value && run.value) void askRules()
            void load()
        },
    })
const addToNotes = () => press('/projects/' + props.project.id + '/release/add', { run: run.value!.id })
const cancelling = ref(false)
const cancel = () => press(runAddress.value + '/cancel', { ...at.value })

/** What the run was told, by commit. */
const toldOf = computed(() => new Map((run.value?.told ?? []).map((c) => [c.commit, c])))
/** What was merged after the notes: what stands before the newest they were told, the newest first. */
const after = computed(() => {
    if (!run.value) return []
    const changes = read.value!.changes
    const newest = changes.findIndex((c) => toldOf.value.has(c.commit))
    return newest < 0 ? changes.filter((c) => !toldOf.value.has(c.commit)) : changes.slice(0, newest)
})
// Once it is merged the branch lists none of them since the release: what was told names them still.
const inIt = computed(() => (run.value?.told ?? []).map((c) => ({ ...c, at: read.value!.changes.find((x) => x.commit === c.commit)?.at ?? '' })))
const inShown = computed(() => (all.value.inIt ? inIt.value : inIt.value.slice(0, 5)))
const leftOut = computed(() => (run.value?.lines ?? []).filter((l) => l.leftOut).map((l) => ({ ...l, change: toldOf.value.get(l.commit) })))
const listed = computed(() => notes(run.value?.section ?? ''))
const changedLine = (text: string) => run.value!.lines.some((l) => l.changed && l.line && l.line.includes(text))

/** Until when Reel's own merges are held; a zero time while the release is being prepared. */
const heldSaid = computed(() => {
    const until = read.value?.held?.until
    if (until === undefined) return ''
    const time = new Date(until)
    const when = time.getFullYear() < 2000 ? 'while the release is under way' : 'until ' + time.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
    return 'Reel holds back its own merges here ' + when + (state.value === 'ready' ? ', so that the notes stay true while you read.' : '.')
})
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
                    <h2>{{ run?.number ? 'Release ' + run.number : heading }}</h2>
                    <div v-if="read.prefixes.length" class="rel-choice">
                        <p>Which tags are this project’s releases?</p>
                        <button v-for="p in read.prefixes" :key="p" type="button" class="btn small" :aria-pressed="p === prefix" @click="choose(p)">{{ p || 'No prefix' }}</button>
                    </div>
                </div>
                <p v-if="read.failed" class="banner fails" role="status">
                    <Icon name="failed" class="tone-fail" /><span class="banner-text"><b>The last run of this release failed.</b> {{ read.failed.reason }} <Link :href="'/projects/' + project.id + '/runs/' + read.failed.id">Open the run</Link></span>
                </p>
                <ReleaseSteps v-if="read.commit || read.plan || run" :steps="steps(read)" />
                <div v-if="run || !read.queueError" class="rel-now">
                    <div v-if="state === 'writing' || state === 'sent'" class="rel-bar">
                        <p v-if="state === 'writing'"><b>{{ run!.number ? 'Agents are writing the notes.' : run!.lines.length ? 'Agents are checking the notes.' : 'An agent reads the changes.' }}</b> Nothing to press.</p>
                        <p v-else-if="run!.request"><b>Nothing to press.</b> Sent: <a :href="run!.request">{{ run!.request }}</a>. It is merged once its checks pass.</p>
                        <p v-else><b>The release is being sent.</b></p>
                        <ReleaseWay v-if="state === 'sent'" :way="wayOut(read)" />
                        <span v-if="state === 'writing' && cancelling" class="rel-ask">
                            <button type="button" class="btn danger" :disabled="busy" @click="cancel">Cancel the run</button>
                            <button type="button" class="btn ghost" @click="cancelling = false">Keep it</button>
                        </span>
                        <button v-else-if="state === 'writing'" type="button" class="btn" :disabled="busy" @click="cancelling = true">Cancel the run</button>
                        <p v-if="refusal" class="rel-refused" role="alert">{{ refusal }}</p>
                    </div>
                    <div v-else-if="state === 'untagged'" class="rel-bar rel-dock">
                        <ReleaseWay :way="wayOut(read)" />
                        <p><b>{{ run!.number }} is merged. It is out once it is tagged.</b></p>
                        <p v-if="run!.tag">Tag <template v-if="read!.released">commit <code>{{ short(read!.released) }}</code></template><template v-else>the commit that merged it</template> as <code>{{ run!.tag }}</code>. The project’s rule: <code>{{ run!.tagRule }}</code>.</p>
                        <p v-else>The project’s rules name no tag.</p>
                        <label class="rel-text">The text for the tag <textarea class="field" rows="4" readonly aria-label="The text for the tag" :value="run!.section"></textarea></label>
                    </div>
                    <div v-else-if="state === 'ended'" class="rel-bar">
                        <p v-if="dropping">Drop <code>{{ plan!.task }}</code>? <template v-if="run!.unknown">Reel does not know whether it was merged. </template>It is given up in Jig and leaves the queue.</p>
                        <p v-else-if="run!.unknown">Reel does not know whether it was merged: <a :href="run!.request">{{ run!.request }}</a></p>
                        <p v-else-if="run!.left">The pull request was not merged: {{ run!.left }}. <a :href="run!.request">{{ run!.request }}</a></p>
                        <p v-else-if="run!.request">The request <a :href="run!.request">{{ run!.request }}</a> is open, and its merge is yours.</p>
                        <p v-else>The notes were sent as the branch <code>{{ run!.branch }}</code>; no request was opened.</p>
                        <p v-if="!dropping && why"><b>The release cannot start yet.</b> {{ why }} <Link v-if="start!.settings" :href="settings">Settings</Link></p>
                        <p v-else-if="!dropping && !run!.unknown && cannot" class="c2">{{ cannot }}</p>
                        <p v-if="!dropping && checking" class="c3">Checking what the start needs.</p>
                        <ReleaseChoices v-if="!dropping" :choices="choices" :picked="chosenAnswers" @pick="pick" />
                        <span v-if="dropping" class="rel-ask" @keydown.escape="dropping = false">
                            <button type="button" class="btn danger" :disabled="busy" @click="drop">Drop the plan</button>
                            <button type="button" class="btn ghost" @click="dropping = false">Keep it</button>
                        </span>
                        <span v-else-if="plan" class="rel-ask">
                            <button v-if="moved" type="button" class="btn primary" :disabled="busy" @click="addToNotes">Add them to the notes</button>
                            <button v-if="why" type="button" class="btn" :class="{ primary: !moved }" @click="load()">Check again</button>
                            <button v-else-if="!plan.left && !run!.unknown" type="button" class="btn" :class="{ primary: !moved }" :disabled="busy || !!cannot || checking" @click="prepare">Prepare it anew</button>
                            <button type="button" class="btn" :disabled="busy" @click="dropping = true">Drop the plan</button>
                        </span>
                        <p v-if="atFoot" class="rel-refused" role="alert">{{ atFoot }}</p>
                    </div>
                    <div v-else-if="run" class="rel-dock">
                        <template v-if="correcting">
                            <p><b>How this project releases</b></p>
                            <p v-if="!rules" class="c3">Reading the project.</p>
                            <p v-else-if="rules.why && !refusal" class="rel-refused" role="alert">{{ rules.why }}</p>
                            <ReleaseChoices :choices="rules?.choices ?? []" :picked="corrected" @pick="(id, value) => (corrections = { ...corrections, [id]: value })" />
                            <p>The agent reads the changes again and asks for the number anew.</p>
                            <p class="c2">Does none of these fit? Write the rules in <code>.ai/knowledge/conventions/releases.md</code> on the main branch, then cancel the run and prepare the release anew.</p>
                        </template>
                        <template v-else-if="state === 'number' && number">
                            <p><b>Which number does this release get?</b></p>
                            <ol class="options">
                                <li v-for="(option, i) in number.options" :key="option">
                                    <button type="button" class="option" :aria-pressed="!own.trim() && picked_ === option" :disabled="busy" @click="(picked_ = option), (own = '')">
                                        <span><b>{{ option }}</b>{{ number.steps[i] ? ', ' + number.steps[i] : '' }}</span>
                                    </button>
                                </li>
                            </ol>
                            <p v-if="number.recommended" class="c2">Recommended: {{ number.recommended }}. {{ number.reason }}</p>
                            <input v-model="own" type="text" class="field own" aria-label="Your own number" placeholder="Or your own number" :disabled="busy" />
                            <template v-if="run.document">
                                <p><b>How this project releases</b> <span class="c2">Found in the project. It is kept with this release and not asked again.</span></p>
                                <!-- A number that was given stands with its rules. -->
                                <p v-if="!run.number"><button type="button" class="btn" :disabled="busy" @click="correct">Change</button></p>
                                <dl class="rel-rules">
                                    <dt>Number</dt><dd><code>{{ run.numberFile || 'in the tag only' }}</code></dd>
                                    <dt>Notes</dt><dd><code>{{ run.notesFile || 'none' }}</code></dd>
                                    <dt>Tag</dt><dd><code>{{ run.tagRule || 'none' }}</code></dd>
                                    <dt>What raises it</dt><dd>{{ run.raises }}</dd>
                                </dl>
                            </template>
                        </template>
                        <template v-else-if="state === 'ready'">
                            <p><b>Release {{ run.number }} with these notes?</b></p>
                            <p v-if="preview?.merges">Reel opens the pull request and merges it once its checks pass. If anything else is merged before that, you are asked again.</p>
                            <p v-else-if="preview && !preview.error">Reel sends the work; the merge stays yours.</p>
                            <p v-if="run.tagRule">The tag stays as the rules say: <code>{{ run.tagRule }}</code>.</p>
                            <p v-if="preview?.error" class="rel-refused" role="alert">{{ preview.error }}</p>
                            <p v-if="unread" class="rel-refused">The main branch was not read, so nothing is sent.</p>
                        </template>
                        <template v-else-if="state === 'moved'">
                            <p><b v-if="after.length">{{ after.length === 1 ? '1 pull request was' : after.length + ' pull requests were' }} merged after these notes. Add {{ after.length === 1 ? 'it' : 'them' }}?</b><b v-else>More was merged after these notes. Add it?</b></p>
                            <p>It goes out with this release, so it is not sent until the notes tell it. If the number should change, you are asked.</p>
                            <p v-if="run.request">The request <a :href="run.request">{{ run.request }}</a> is not merged.</p>
                        </template>
                        <template v-else>
                            <p><b>{{ stopSaid }}</b></p>
                            <p v-if="run.reason">{{ run.reason }}</p>
                            <p v-else-if="run.need === 'unknown'" class="c2">Why it stopped: <NoData why="The record does not say why." /></p>
                            <p v-for="q in run.questions" :key="q.id">{{ q.text }}</p>
                            <p class="c2">{{ stopWay }}</p>
                        </template>
                        <div class="actions">
                            <template v-if="correcting">
                                <button type="button" class="btn primary" :disabled="busy || !differs" @click="startAgain">Start again with these rules</button>
                                <button type="button" class="btn" :disabled="busy" @click="keepRules">Leave the rules as they were</button>
                            </template>
                            <template v-else-if="cancelling">
                                <button type="button" class="btn danger" :disabled="busy" @click="cancel">Cancel the run</button>
                                <button type="button" class="btn ghost" @click="cancelling = false">Keep it</button>
                            </template>
                            <template v-else>
                                <button v-if="state === 'number'" type="button" class="btn primary" :disabled="busy || !choice" @click="answerNumber">Write the notes for {{ choice }}</button>
                                <button v-if="state === 'ready'" type="button" class="btn primary" :disabled="busy || unread || !preview?.digest" @click="send">Release {{ run.number }}</button>
                                <button v-if="state === 'moved'" type="button" class="btn primary" :disabled="busy || !run.again" @click="addToNotes">Add them to the notes</button>
                                <Link v-if="state === 'ready'" class="btn" :href="runAddress">Discuss the notes</Link>
                                <Link v-if="state === 'stopped'" class="btn primary" :href="runAddress">Open the run</Link>
                                <button v-if="unfinished" type="button" class="btn" :disabled="busy" @click="cancelling = true">Cancel the run</button>
                            </template>
                        </div>
                        <p v-if="refusal" class="rel-refused" role="alert">{{ refusal }}</p>
                    </div>
                    <div v-else class="rel-bar">
                        <template v-if="!plan">
                            <p v-if="picked.length"><b>{{ picked.length === 1 ? '1 task' : picked.length + ' tasks' }} chosen.</b> The release waits in the queue until {{ picked.length === 1 ? 'it is' : 'they are' }} merged, as <code>{{ read.next }}</code>.</p>
                            <p v-else-if="straight && why"><b>The release cannot start yet.</b> {{ why }} <Link v-if="start!.settings" :href="settings">Settings</Link></p>
                            <p v-else-if="straight"><b>{{ read.changes.length === 1 ? '1 change is' : read.changes.length + ' changes are' }} ready to go out.</b> An agent reads {{ read.changes.length === 1 ? 'it' : 'them' }} and proposes a number. To wait for more, add a task from the queue.</p>
                            <p v-else><b>{{ cannot || 'Nothing is merged yet.' }}</b> A plan can be filed now, as <code>{{ read.next }}</code>.</p>
                            <p v-if="straight && checking" class="c3">Checking what the start needs.</p>
                            <ReleaseChoices v-if="straight" :choices="choices" :picked="chosenAnswers" @pick="pick" />
                            <button v-if="straight && why" type="button" class="btn primary" @click="load()">Check again</button>
                            <button v-else-if="straight" type="button" class="btn primary" :disabled="busy || checking" @click="planAndPrepare">Go to the number</button>
                            <button v-else type="button" class="btn primary" :disabled="busy" @click="planned">Plan the release</button>
                        </template>
                        <p v-else-if="plan.started"><code>{{ plan.task }}</code> was started in Jig: finish it there.</p>
                        <template v-else>
                            <p v-if="dropping">Drop <code>{{ plan.task }}</code>? It is given up in Jig and leaves the queue.</p>
                            <p v-else-if="plan.left"><code>{{ plan.task }}</code> is out of the queue and not given up in Jig. Drop the plan to finish.</p>
                            <p v-else-if="plan.waits.length"><b>{{ plan.waits.length === 1 ? 'One task is' : plan.waits.length + ' tasks are' }} not merged yet.</b> Wait for {{ plan.waits.length === 1 ? 'it' : 'them' }}, or take {{ plan.waits.length === 1 ? 'it' : 'them' }} out and go on.</p>
                            <p v-else-if="why"><b>The release cannot start yet.</b> {{ why }} <Link v-if="start!.settings" :href="settings">Settings</Link></p>
                            <p v-else><b>Everything is in.</b> An agent reads the changes and proposes a number.<template v-if="start?.found"> How this project releases was found in its files; you see it beside the number.</template></p>
                            <p v-if="!dropping && !plan.left && !plan.waits.length && cannot && !why" class="c2">{{ cannot }}</p>
                            <p v-if="!dropping && checking" class="c3">Checking what the start needs.</p>
                            <ReleaseChoices v-if="!dropping" :choices="choices" :picked="chosenAnswers" @pick="pick" />
                            <span v-if="dropping" class="rel-ask" @keydown.escape="dropping = false">
                                <button type="button" class="btn danger" :disabled="busy" @click="drop">Drop the plan</button>
                                <button type="button" class="btn ghost" @click="dropping = false">Keep it</button>
                            </span>
                            <span v-else class="rel-ask">
                                <button v-if="why" type="button" class="btn primary" @click="load()">Check again</button>
                                <button v-else-if="!plan.left" type="button" class="btn primary" :disabled="busy || !!plan.waits.length || !!cannot || checking" @click="prepare">Go to the number</button>
                                <button type="button" class="btn" :disabled="busy" @click="dropping = true">Drop the plan</button>
                            </span>
                        </template>
                        <p v-if="atFoot" class="rel-refused" role="alert">{{ atFoot }}</p>
                    </div>
                    <p v-if="heldSaid" class="c2 rel-held">{{ heldSaid }}</p>
                </div>
                <p v-if="read.plan?.others.length" class="banner quiet">
                    <Icon name="pause" /><span class="banner-text">More than one release task is queued: also {{ read.plan.others.join(', ') }}.</span>
                </p>
                <p v-if="run?.earlier" class="banner quiet">
                    <Icon name="pause" /><span class="banner-text">Close the request of the notes written before: <a :href="run.earlier">{{ run.earlier }}</a>. Reel closes no request.</span>
                </p>
                <template v-if="run">
                    <section v-if="moved && after.length" aria-labelledby="rel-after">
                        <h2 id="rel-after" class="queue-head">Merged after the notes <span class="c3">{{ after.length }}</span></h2>
                        <ul>
                            <li v-for="c in after" :key="c.commit" class="rel-row">
                                <div class="what"><b>{{ c.title }}</b><code v-if="c.task">{{ c.task }}</code><span v-else class="c3">no task</span></div>
                                <Status :said="merged" />
                                <span class="why c2">{{ request(c.request) }}</span>
                                <span class="n c3">{{ day(c.at) }}</span>
                            </li>
                        </ul>
                    </section>
                    <section v-if="listed.length" aria-labelledby="rel-notes">
                        <h2 id="rel-notes" class="queue-head">What people will read <span class="c3">{{ run.notesFile }}</span></h2>
                        <ul class="rel-notes">
                            <li v-for="(block, i) in listed" :key="i" :class="'n-' + block.kind">
                                <component :is="block.kind === 'head' ? 'h3' : 'span'"
                                    ><template v-for="(part, j) in block.spans" :key="j"
                                        ><component :is="part.bold ? 'b' : 'span'"><code v-if="part.code">{{ part.text }}</code><template v-else>{{ part.text }}</template></component></template
                                    ></component
                                >
                                <span v-if="changedLine(block.raw)" class="c3"> Changed</span>
                            </li>
                        </ul>
                    </section>
                    <section v-else aria-labelledby="rel-this">
                        <h2 id="rel-this" class="queue-head">In this release <span class="c3">{{ inIt.length }}</span></h2>
                        <ul>
                            <li v-for="c in inShown" :key="c.commit" class="rel-row">
                                <div class="what"><b>{{ c.title }}</b><code v-if="c.task">{{ c.task }}</code><span v-else class="c3">no task</span></div>
                                <Status :said="merged" />
                                <span class="why c2">{{ request(c.request) }}</span>
                                <span class="n c3">{{ c.at ? day(c.at) : '' }}</span>
                            </li>
                        </ul>
                        <p v-if="inShown.length < inIt.length" class="rel-line"><button type="button" class="btn small ghost" @click="all.inIt = true">Show {{ inIt.length - inShown.length }} more</button></p>
                    </section>
                    <section v-if="run.document && state !== 'number'" aria-labelledby="rel-document">
                        <h2 id="rel-document" class="queue-head">How this project releases</h2>
                        <p class="rel-line c2">The branch has no document of these rules yet: this release adds it, with this text.</p>
                        <pre class="rel-document">{{ run.document }}</pre>
                    </section>
                    <details v-if="leftOut.length" class="rel-fold">
                        <summary>Left out of the notes <span class="c3">{{ leftOut.length }}</span></summary>
                        <ul>
                            <li v-for="l in leftOut" :key="l.commit" class="rel-row">
                                <div class="what"><b>{{ l.change?.title ?? short(l.commit) }}</b><code v-if="l.change?.task">{{ l.change.task }}</code><span v-if="l.change?.request" class="c3">{{ ' ' + request(l.change.request) }}</span></div>
                                <span class="why wide c2">{{ l.leftOut }}</span>
                            </li>
                        </ul>
                    </details>
                </template>
                <section v-if="!run && (plan ? !plan.left && plan.chosen : waits.length)" aria-labelledby="rel-waits">
                    <h2 id="rel-waits" class="queue-head">Waits for <span class="c3">{{ waitsSaid }}</span></h2>
                    <p v-if="!waits.length" class="rel-line c2">Everything chosen is merged.</p>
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
                <section v-if="!run && read.commit && !undecided" aria-labelledby="rel-in">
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
                <details v-else-if="!run" class="rel-fold">
                    <summary>{{ open ? 'Add a task from the queue' : 'In the queue' }} <span class="c3">{{ rest.length }}</span></summary>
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
                </details>
                <details v-if="read.commit && !undecided" class="rel-fold">
                    <summary>Details <span class="c3">{{ run ? 'last release, commits, files and rules' : 'last release and commits' }}</span></summary>
                    <div class="rel-details">
                        <p v-if="!undecided" class="c2">
                            <template v-if="first">The project has no release yet: no tag names a number. The notes of a first release tell what the project does, not every pull request.</template>
                            <template v-else>
                                <template v-if="tag">The last release is <b>{{ tag.number }}</b>, tagged <code>{{ tag.name }}</code> on {{ day(tag.at) }}.</template>
                                <template v-else-if="read.untagged">The last release is merged<template v-if="read.released">, as commit <code>{{ read.released.slice(0, 7) }}</code>,</template> and not tagged yet<template v-if="read.tag">; the last tag is <code>{{ read.tag.name }}</code></template>.</template>
                                <template v-else-if="read.released">No tag names the number of the last release, which came with commit <code>{{ read.released.slice(0, 7) }}</code>.</template>
                                <template v-else>No tag names the number of the last release.</template>
                                <template v-if="!read.released">{{ ' ' }}Which commit brought it cannot be told, so all since its notes is listed.</template>
                                <template v-if="!run">{{ ' ' }}What is merged goes in by itself.</template>
                                <template v-else-if="state === 'number'">{{ ' ' }}Everything you chose is in. An agent has read {{ run.told.length === 1 ? 'the one change' : 'all ' + run.told.length + ' changes' }}.</template
                                ><template v-if="!read.described"> What was merged between its notes and the release is not known.</template>
                            </template>
                            <template v-if="read.plan">{{ ' ' }}Planned as <code>{{ read.plan.task }}</code>.</template>
                        </p>
                        <p v-if="run && (state === 'ready' || moved)" class="c2">
                            The notes tell everything merged up to <code>{{ short(run.base) }}</code
                            ><template v-if="state === 'ready' && !unread && read.commit === run.base">, the newest commit of the main branch</template
                            >.<template v-if="state === 'ready'"> A second agent held each line against the changes.</template
                            ><template v-if="moved"> The main branch is at <code>{{ short(read.commit) }}</code> now.</template>
                        </p>
                    </div>
                    <p v-if="!run && first && !plan?.left" class="rel-line">
                        <input v-model.lazy="from" class="field" aria-label="Count the first release from a commit" placeholder="Count from a commit (full hash), or leave empty for the whole branch" />
                    </p>
                    <template v-if="run">
                        <dl class="rel-rules">
                            <dt>Number</dt><dd><code>{{ run.numberFile || 'in the tag only' }}</code></dd>
                            <dt>Notes</dt><dd><code>{{ run.notesFile || 'none' }}</code></dd>
                            <dt>Tag</dt><dd><code>{{ run.tagRule || 'none' }}</code></dd>
                        </dl>
                        <template v-if="preview?.changes.length">
                            <h2 class="queue-head">What the pull request changes <span class="c3">{{ preview.changes.length }} files</span></h2>
                            <ul>
                                <li v-for="c in preview.changes" :key="c.path" class="rel-line"><code>{{ c.path }}</code></li>
                            </ul>
                        </template>
                    </template>
                </details>
            </template>
        </div>
    </AppLayout>
</template>
