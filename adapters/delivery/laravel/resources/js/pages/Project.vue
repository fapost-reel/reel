<script setup lang="ts">
import { Link, router, usePage } from '@inertiajs/vue3'
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useAction } from '../actions'
import AfterMerge from '../components/AfterMerge.vue'
import Agreement from '../components/Agreement.vue'
import AppLayout from '../components/AppLayout.vue'
import CancelRun from '../components/CancelRun.vue'
import CardPanel from '../components/CardPanel.vue'
import ChannelPanel from '../components/ChannelPanel.vue'
import Defects from '../components/Defects.vue'
import Conversation from '../components/Conversation.vue'
import CopyId from '../components/CopyId.vue'
import Dock from '../components/Dock.vue'
import Findings from '../components/Findings.vue'
import FirstRunBlock from '../components/FirstRun.vue'
import HeldSaid from '../components/HeldSaid.vue'
import Icon from '../components/Icon.vue'
import IssueChange from '../components/IssueChange.vue'
import Judged from '../components/Judged.vue'
import LeftDock from '../components/LeftDock.vue'
import MergeAsk from '../components/MergeAsk.vue'
import NodePanel from '../components/NodePanel.vue'
import OutsidePanel from '../components/OutsidePanel.vue'
import Paused from '../components/Paused.vue'
import ReviewRounds from '../components/ReviewRounds.vue'
import RouteTable from '../components/RouteTable.vue'
import Proposals from '../components/Proposals.vue'
import RunArtifacts from '../components/RunArtifacts.vue'
import RunControl from '../components/RunControl.vue'
import RunOn from '../components/RunOn.vue'
import RunStatus from '../components/RunStatus.vue'
import SidePanel from '../components/SidePanel.vue'
import TalkWaits from '../components/TalkWaits.vue'
import TaskRuns from '../components/TaskRuns.vue'
import { useClock } from '../clock'
import { moment } from '../format'
import { holdsThree } from '../gate'
import { stepOf } from '../route'
import { merge } from '../live'
import { mark } from '../scripts'
import { choose, frameProps, reload, useLive } from '../socket'
import { useHeldStarts } from '../starts'
import type { DocumentKind, FirstRun, Frame, IssueSeen, JournalPart, Node, Proposal, Run, Talk, Tracker, Waiting } from '../types'

const props = defineProps<Frame & { run: Run | null; node: Node | null; journal: JournalPart; waiting: Waiting | null; proposals?: Proposal[]; issue?: IssueSeen | null; tracker?: Tracker; talk?: Talk | null; first?: FirstRun }>()

const held = shallowRef(merge(null, props.journal))
watch(
    () => props.journal,
    (part) => (held.value = merge(held.value, part)),
)

const { busy, refusal, post } = useAction()
watch(
    () => props.run?.id,
    () => (refusal.value = ''),
)
/** The proposal that the decision itself answers, so that the person's press takes it; any other has a button of its own. */
const own = computed(() => {
    const need = props.waiting?.need ?? ''
    const kind = ({ question: 'answer', circling: 'answer', send: 'send' } as Record<string, string>)[need] ?? (props.run?.asked ? 'merge' : '')
    return props.proposals?.find((p) => p.kind === kind) ?? null
})
const loose = computed(() => (props.proposals ?? []).filter((p) => p !== own.value))
const settle = (p: Proposal, what: 'take' | 'decline', data: Record<string, unknown> = {}) => post('/projects/' + props.project.id + '/proposals/' + p.id + '/' + what, data)

function act(path: string, data: Record<string, unknown> = {}) {
    const p = own.value
    // To leave a pull request open is the person's own word, and no yes to the proposal.
    if (p?.kind === path && (path !== 'merge' || data.merge)) return settle(p, 'take', path === 'answer' ? { answers: data.answers } : path === 'send' ? { digest: data.digest, merge: data.merge } : {})
    post('/projects/' + props.project.id + '/runs/' + props.run!.id + '/' + path, data)
}
/** What the yes of this run was to, in words. */
const texts = computed(() => (props.run && holdsThree(props.run.class, props.run.stages) ? 'the specification, the alternatives and the design' : 'the design'))
const gate = computed(() => (props.run && props.waiting?.need === 'gate' ? props.waiting.gate : null))
const unshipped = computed(() => props.run?.status === 'completed' && !props.run.stages.some((s) => s.name === 'ship'))

type View = 'work' | 'artifacts' | 'talk' | 'decision'
/** What the list of artifacts holds beside what the stages made. */
const others = computed(() => {
    const { run, issue } = props
    if (!run) return []
    const list: { item: string; name: string; asks?: boolean }[] = []
    if (run.judged || run.criteria || (run.runs?.length ?? 0) > 1 || issue) list.push({ item: 'task', name: 'Class and criteria' })
    if (run.findings?.length) list.push({ item: 'findings', name: 'Findings ' + run.findings.length, asks: run.status === 'waiting' && run.need === 'review' })
    if (run.scripts) list.push({ item: 'scripts', name: 'After the merge', asks: !!mark(run.script) })
    return list
})
/** The tabs under the run's line. */
const views = computed(() => {
    // A message on its way waits for nobody.
    const message = props.run?.channel?.ask
    const list: { view: View; name: string; asks?: boolean }[] = [
        { view: 'work', name: 'Stages and journal', asks: !!props.run?.card?.ask || (!!message && message.state !== 'sending') },
        { view: 'artifacts', name: 'Artifacts', asks: others.value.some((o) => o.asks) },
    ]
    if (talking.value) list.push({ view: 'talk', name: 'Conversation', asks: talking.value === 'agreement' || (talking.value === 'broken' && props.run?.status === 'waiting') })
    // A pause asks for nothing, so it is not in the colour of waiting.
    if (decides.value) list.push(props.waiting?.need === 'paused' && !loose.value.length ? { view: 'decision', name: 'Paused' } : { view: 'decision', name: 'Your decision', asks: true })
    return list
})
// An agent's words lead to its proposal.
const picked = ref<View>(location.hash.startsWith('#proposal') ? 'decision' : 'work')
const view = computed<View>(() => (views.value.some((v) => v.view === picked.value) ? picked.value : 'work'))
/** What is chosen in the list of artifacts, "" until the person chooses. */
const chosenItem = ref('')
const item = computed({
    get: () => {
        const documents = props.waiting?.gate?.documents ?? []
        const there = chosenItem.value === 'node' || chosenItem.value.startsWith('file:') || documents.some((d) => d.kind === chosenItem.value) || others.value.some((o) => o.item === chosenItem.value)
        if (there) return chosenItem.value
        return others.value.find((o) => o.asks)?.item ?? documents[0]?.kind ?? (props.node?.output ? 'node' : (others.value[0]?.item ?? 'node'))
    },
    set: (to) => (chosenItem.value = to),
})
/** The documents of the gate that were on the screen. A yes is given only once each was. */
const seen = ref(new Set<string>())
// Another run, or another thing to decide, starts from the stages again.
watch(
    () => [props.run?.id, props.waiting?.node, props.waiting?.stop, props.waiting?.gate?.digest].join(),
    () => {
        // To discuss a stage may stop it, and the conversation stays in sight.
        if (picked.value !== 'talk') picked.value = 'work'
        chosenItem.value = ''
        seen.value.clear()
    },
)
/** A run that ended without its work and has none after it: its task is in the backlog again. A small fix had a tree of its own, which this start would not give. */
const startsAgain = computed(() => {
    const run = props.run
    if (!run || run.fix || !['cancelled', 'failed'].includes(run.status)) return false
    return ![...props.runs.filter((r) => r.task === run.task), ...(run.runs ?? [])].some((r) => r.createdAt > run.createdAt)
})

const holds = useHeldStarts(() => props.project.id, () => (startsAgain.value ? [props.run!.task] : []), () => props.runs)

/** A pause that was asked for and waits behind the question the run stops at. */
const pauseAsked = computed(() => !!props.run?.pause && !props.run.pause.honoured)

// A page open on the run that only judged the class goes on to the run that does the work. One the
// person opened after it was replaced stays.
watch(
    () => props.run,
    (run, before) => {
        if (!run || !before || run.id !== before.id || run.class || !run.next) return
        if (before.status !== 'superseded' && run.status === 'superseded') router.visit('/projects/' + props.project.id + '/runs/' + run.next)
    },
)

/** A stage not started, or one outside Reel, that the person looks at instead of a node. */
const chosen = ref<string>()
watch(
    () => props.run?.id,
    () => (chosen.value = undefined),
)
// A stage that has started since shows its node.
const stage = computed(() => props.run?.stages.find((s) => s.name === chosen.value && s.nodes.length === 0))
const outside = computed(() => props.run?.outside?.find((s) => s.name === chosen.value))

/** What brings the run of the page up to date, or the queue while there is none. */
const runRequest = () => ({
    only: [...frameProps, 'run', 'node', 'journal', 'waiting', 'proposals', 'issue', 'talk', ...(props.run ? [] : ['first'])],
    headers: { 'X-Reel-After': String(held.value.cursor) },
})

// Jig changes the queue's file too, and writes no event of it. The run is asked for along with
// it: a project that has one by now answers with that run's page, without the queue.
function reread() {
    if (props.run) return
    const { only, headers } = runRequest()
    void reload(only, headers)
}
onMounted(() => window.addEventListener('focus', reread))
onBeforeUnmount(() => window.removeEventListener('focus', reread))

/** A task filed to mend a defect moves in runs of its own too, and stands on the run that broke. */
const mended = () => props.run?.defects?.marks.some((d) => d.task)

const connection = useLive({
    project: props.project.id,
    run: () => props.run?.id ?? '',
    // The task a run waits for moves in runs of its own, whose messages ask for the frame alone.
    request: (part) => (part === 'run' ? runRequest() : { only: [...frameProps, ...(props.waiting?.breakage ? ['waiting'] : []), ...(mended() ? ['run'] : [])] }),
})

// Bars grow only while the page hears from Reel.
const clock = useClock(
    () => props.now,
    () => connection.value === 'live' || connection.value === 'connecting',
)

function showNode(id: string) {
    chosen.value = undefined
    choose((done) =>
        router.get(
            '/projects/' + props.project.id + '/runs/' + props.run!.id,
            { node: id },
            { only: ['node'], preserveState: true, preserveScroll: true, onFinish: done },
        ),
    )
}

/** Where the run is now, whatever the person looks at. */
const step = computed(() => (props.run ? stepOf(props.run, props.waiting) : null))
function showStep() {
    picked.value = 'work'
    if (step.value?.node) showNode(step.value.node)
    else chosen.value = step.value?.stage
}

// The conversation this window has open. It stays while the person looks at another node.
const chat = ref<{ n: number; node: string; stage: string; ask: string; continues: boolean } | null>(null)
let opened = 0
/** The name of this window's last conversation: it is not "another window" while the props catch up. */
const mine = ref('')
/** Why this window's terminal ended, where the run's own state does not say it. */
const broke = ref('')
watch(
    () => props.run?.id,
    () => {
        chat.value = null
        broke.value = mine.value = ''
    },
)

function discuss(node: string, stage: string) {
    // What is known of a node is what was shown of it.
    const known = props.node?.id === node ? props.node.discuss : undefined
    broke.value = ''
    picked.value = 'talk'
    chat.value = { n: ++opened, node, stage, ask: known?.ask ?? '', continues: !!known?.continues }
}
function chatOver(why = '') {
    chat.value = null
    broke.value = why
}

const draft = computed(() => props.talk?.draft ?? null)
/** At a gate what was agreed about one of its documents goes into the remark, not into a text of its own. */
const gateDraft = computed(() => (gate.value && draft.value?.text && ['design', 'specify', 'alternatives'].includes(draft.value.stage) ? draft.value : null))
const address = computed(() => '/projects/' + props.project.id + '/runs/' + props.run?.id)

/** What there is to show of a conversation; "" when there is none. */
const talking = computed<'' | 'chat' | 'agreement' | 'ending' | 'elsewhere' | 'broken'>(() => {
    const talk = props.talk
    if (!props.run) return ''
    if (chat.value) return 'chat'
    if (draft.value && !gateDraft.value) return 'agreement'
    // This window's own, with no end written yet: it has not broken off.
    if (!draft.value && talk && talk.name === mine.value && !talk.how) return 'ending'
    if (talk?.live && talk.name !== mine.value) return 'elsewhere'
    if (!draft.value && talk?.holds && !talk.live && talk.how !== 'agreement' && talk.how) return 'broken'
    return props.waiting?.need === 'discussed' && !draft.value ? 'broken' : ''
})

/** Whether something waits for the person's word. A conversation holds the run and stands before any stop but a gate. */
const stops = computed(() => !!props.run && (!!gate.value || (!talking.value && (!!props.waiting || !!props.run.asked || !!props.run.pullLeft?.waits))))
const decides = computed(() => stops.value || loose.value.length > 0)

// Watched here, for the tabs ask what is above.
watch([view, item, gate], () => {
    if (view.value === 'artifacts' && gate.value?.documents.some((d) => d.kind === item.value)) seen.value.add(item.value)
}, { flush: 'post' })
const unread = computed(() => (gate.value?.documents ?? []).map((d) => d.kind).filter((kind) => !seen.value.has(kind)))
function read(document: DocumentKind) {
    picked.value = 'artifacts'
    chosenItem.value = document
}

// The agreement is about one node: what it says of running again is there.
watch(
    () => (talking.value === 'agreement' ? draft.value?.digest : ''),
    (digest) => {
        if (digest && draft.value && props.node?.id !== draft.value.node) showNode(draft.value.node)
    },
    { immediate: true },
)

const page = usePage()

function loadOlder() {
    router.get(
        page.url,
        { before: held.value.events[0].seq },
        { only: ['journal'], preserveState: true, preserveScroll: true, preserveUrl: true, async: true },
    )
}
</script>

<template>
    <AppLayout :frame="$props" :connection="connection" :run="run?.id" :task="run?.task">
        <template #title>
            <template v-if="run">
                <h1>{{ run.task }}</h1>
                <CopyId :id="run.task" :key="run.id" />
                <span v-if="run.class || run.status !== 'superseded'" class="tag">{{ run.class || 'no class yet' }}</span>
                <span v-if="run.depth" class="tag">{{ run.depth }}</span>
                <span v-if="run.lowered" class="c2">lowered from {{ run.lowered.from }}: {{ run.lowered.reason }}</span>
                <span class="tag">{{ run.mode }}</span>
                <span class="run-controls">
                    <RunControl :run="run" :busy="busy" @act="act" />
                    <CancelRun :run="run" :busy="busy" @cancel="act('cancel', $event)" />
                </span>
            </template>
            <h1 v-else>{{ project.name }}</h1>
        </template>

        <FirstRunBlock v-if="!run" :key="project.id" :project="project.id" :autopilot="autopilot" :first="first" />
        <div v-else class="run-view">
            <RunStatus :run="run" :clock="clock" :step="step" @step="showStep">
                <RunOn :project="project.id" :run="run" :waiting="waiting" :again="startsAgain" :busy="busy" @act="act" @refused="holds.again()" />
            </RunStatus>
            <div class="run-said">
                <p v-if="run.status === 'superseded' && run.next" class="banner quiet superseded">
                    <Icon name="pending" />
                    <span class="banner-text">
                        {{ run.class ? 'Another run goes on with this work.' : 'This run judged the class. The work goes on in the next run.' }}
                        <Link :href="'/projects/' + project.id + '/runs/' + run.next">Open the next run</Link>
                    </span>
                </p>
                <p v-if="run.continues" class="banner quiet">
                    <Icon name="pending" />
                    <span class="banner-text">
                        This run continues an earlier one on a newer commit, with the same change.
                        <Link :href="'/projects/' + project.id + '/runs/' + run.continues">Open the earlier run</Link>
                    </span>
                </p>
                <p v-if="run.resolves" class="banner quiet">
                    <Icon name="pending" />
                    <span class="banner-text">
                        This run resolves a conflict in the pull request of an earlier one.
                        <Link :href="'/projects/' + project.id + '/runs/' + run.resolves">Open the earlier run</Link>
                    </span>
                </p>
                <p v-if="run.resolved_by" class="banner quiet">
                    <Icon name="pending" />
                    <span class="banner-text">
                        A run was started that resolves a conflict in this pull request.
                        <Link :href="'/projects/' + project.id + '/runs/' + run.resolved_by">Open that run</Link>
                    </span>
                </p>
                <p v-if="unshipped" class="banner quiet"><Icon name="pending" /><span class="banner-text">This route has no ship stage; nothing was sent.</span></p>
                <p v-if="run.left" class="banner quiet"><Icon name="pending" /><span class="banner-text">In the checkout: {{ run.left }}</span></p>
                <HeldSaid v-if="holds.held.value[run.task]" :held="holds.held.value[run.task]!" :asking="holds.asking.value" :at="'/projects/' + project.id" @again="holds.again()" />
                <!-- Until Reel answers what holds a start: without a word of what was left the folder may be clean, or not looked at yet. -->
                <p v-else-if="startsAgain && run.mode === 'manual' && !holds.answered.value" class="banner quiet">
                    <Icon name="pending" />
                    <span v-if="run.left" class="banner-text">To run {{ run.task }} again, first commit, stash or undo these changes.</span>
                    <span v-else class="banner-text">To run {{ run.task }} again, the project folder must have no uncommitted changes.</span>
                </p>
                <p v-if="run.approved" class="banner quiet">
                    <Icon name="pending" /><span class="banner-text">{{ run.approved.by === 'reel' ? 'Reel approved ' + texts + ' itself: this run goes without stops.' : 'You approved ' + texts + '.' }}</span>
                </p>
                <p v-if="refusal" class="banner fails" role="alert"><Icon name="failed" class="tone-fail" /><span class="banner-text">{{ refusal }}</span></p>
                <p v-if="broke && talking !== 'broken'" class="banner fails" role="alert"><Icon name="failed" class="tone-fail" /><span class="banner-text">{{ broke }}</span></p>
            </div>
            <div class="run-tabs" role="group" aria-label="Show of the run">
                <button v-for="v in views" :key="v.view" type="button" class="run-tab" :class="{ asks: v.asks }" :aria-label="v.asks ? v.name + ', waits for you' : undefined" :aria-pressed="v.view === view" @click="picked = v.view"><Icon v-if="v.asks" name="waiting" />{{ v.name }}</button>
            </div>
            <!-- Hidden, never taken away: what was written, unfolded or scrolled to is there on the way back. -->
            <div v-show="view === 'work'" class="run-window run-work">
                <RouteTable :step="step" :stages="run.stages" :outside="run.outside" :review="run.review" :card="run.card" :completed="run.status === 'completed'" :clock="clock" :node="node?.id" :stage="(stage ?? outside)?.name" @node="showNode" @stage="chosen = $event" />
                <ReviewRounds v-if="run.review" :review="run.review" :clock="clock" />
                <CardPanel v-if="run.card" :card="run.card" :busy="busy" @answer="act('card', $event)" />
                <ChannelPanel v-if="run.channel" :key="run.id" :channel="run.channel" :busy="busy" @answer="act('message', $event)" />
                <Defects v-if="run.defects" :key="run.id" :defects="run.defects" :project="project.id" :run="run.id" :busy="busy" @mark="act('defect', $event)" @back="act('defect/back', $event)" />
                <div class="detail">
                    <OutsidePanel v-if="outside" :stage="outside" :review="run.review" :clock="clock" :busy="busy" @end="act('end-external', $event)" />
                    <NodePanel v-else :project="project.id" :node="node" :stage="stage" :base-commit="run.baseCommit" :run="run" :clock="clock" :busy="busy" :talking="!!chat" @again="act('check-again', { left: $event })" @stop="act('stop', $event)" @hold="act('hold-merge', $event)" @discuss="discuss($event, node!.stage)" />
                    <SidePanel :key="run.id" :events="held.events" :stages="run.stages" :older="held.older" :live="connection === 'live'" :history="run.history ?? []" :outside="run.outside" :root="journal.root ?? ''" :repairs="journal.repairs ?? 0" :resolves="!!run.resolves" :now="clock" @older="loadOlder" />
                </div>
            </div>
            <div v-show="view === 'artifacts'" class="run-window">
                <RunArtifacts v-model="item" :stages="run.stages" :node="node" :gate="waiting?.gate" :gate-key="[waiting?.node, waiting?.stop, waiting?.gate?.digest].join()" :others="others" @node="showNode">
                    <div v-show="item === 'task'">
                        <Judged :run="run" :address="'/projects/' + project.id + '/runs/'" />
                        <TaskRuns :key="run.id" :runs="run.runs ?? []" :current="run.id" :address="'/projects/' + project.id + '/runs/'" :now="now" />
                        <!-- Keyed by the task: an answer about one issue never stands under another. -->
                        <IssueChange v-if="issue" :key="project.id + '/' + run.task" :project="project.id" :task="run.task" :issue="issue" :tracker="tracker" />
                    </div>
                    <Findings v-if="run.findings?.length" v-show="item === 'findings'" :findings="run.findings" :waits="run.status === 'waiting' && run.need === 'review'" />
                    <AfterMerge
                        v-if="run.scripts"
                        v-show="item === 'scripts'"
                        :key="run.id"
                        :scripts="run.scripts"
                        :address="'/projects/' + project.id + '/runs/' + run.id"
                        :settings="'/projects/' + project.id + '/settings#team'"
                        :clock="clock"
                    />
                </RunArtifacts>
            </div>
            <div v-if="talking" v-show="view === 'talk'" class="run-window">
                <Conversation
                    v-if="chat"
                    :key="chat.n"
                    :address="address"
                    :run="run"
                    :node="chat.node"
                    :stage="chat.stage"
                    :ask="chat.ask"
                    :continues="chat.continues"
                    :note="talk?.name === mine ? talk.note : ''"
                    @started="mine = $event"
                    @ended="chatOver()"
                    @broke="chatOver"
                />
                <Agreement
                    v-else-if="talking === 'agreement'"
                    :key="draft!.digest"
                    :address="address"
                    :draft="draft!"
                    :discuss="node?.id === draft!.node ? node.discuss : undefined"
                    :stops="run.stoppable?.node === draft!.node"
                    :note="talk!.note"
                    @again="discuss(draft!.node, draft!.stage)"
                />
                <section v-else-if="talking === 'ending'" class="dock quiet" aria-label="Conversation">
                    <p role="status">The conversation is ending.</p>
                </section>
                <TalkWaits
                    v-else-if="talking === 'elsewhere' || talking === 'broken'"
                    :address="address"
                    :run="run"
                    :waiting="waiting"
                    :talk="talk ?? null"
                    :elsewhere="talking === 'elsewhere'"
                    :why="talk?.name === mine ? broke : ''"
                    @again="discuss(talk!.node, talk!.stage)"
                />
            </div>
            <div v-if="decides" v-show="view === 'decision'" class="run-window">
                <Proposals :project="project.id" :proposals="loose" />
                <template v-if="stops">
                <Paused v-if="waiting?.need === 'paused'" :run="run" :waiting="waiting" :busy="busy" :clock="clock" :address="address" @act="act" />
                <Dock v-else-if="waiting" :away="view !== 'decision'" :waiting="waiting" :run-class="run.class" :busy="busy" :pause="pauseAsked" :stopped="run.stopped" :findings="run.findings" :address="address" :talk="talk" :talking="!!chat || !!talk?.live" :unread="unread" :draft="own" @dismiss="settle($event, 'decline')" @read="read" @act="act" @discuss="discuss" />
                <template v-else-if="run.asked">
                    <div v-if="own" :id="'proposal-' + own.id" class="proposal proposals">
                        <p class="c2">An agent proposes to merge it ({{ own.client }}), {{ moment(own.madeAt) }}.</p>
                        <p>{{ own.reason }}</p>
                        <button type="button" class="btn small" :disabled="busy" @click="settle(own, 'decline')">Dismiss the proposal</button>
                    </div>
                    <MergeAsk :asked="run.asked" :own="run.own" :free="run.mode === 'free'" :busy="busy" @answer="act('merge', $event)" />
                </template>
                <LeftDock v-else-if="run.pullLeft?.waits" :left="run.pullLeft" :busy="busy" @again="act('check-again', { left: $event })" />
                </template>
            </div>
        </div>
    </AppLayout>
</template>
