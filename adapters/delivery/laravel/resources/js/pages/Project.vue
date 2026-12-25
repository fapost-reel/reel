<script setup lang="ts">
import { Link, router, usePage } from '@inertiajs/vue3'
import { computed, ref, shallowRef, watch } from 'vue'
import { useAction } from '../actions'
import AfterMerge from '../components/AfterMerge.vue'
import AppLayout from '../components/AppLayout.vue'
import CancelRun from '../components/CancelRun.vue'
import Design from '../components/Design.vue'
import Dock from '../components/Dock.vue'
import Findings from '../components/Findings.vue'
import GateLine from '../components/GateLine.vue'
import Icon from '../components/Icon.vue'
import IssueChange from '../components/IssueChange.vue'
import Judged from '../components/Judged.vue'
import MergeAsk from '../components/MergeAsk.vue'
import NodePanel from '../components/NodePanel.vue'
import Paused from '../components/Paused.vue'
import RouteTable from '../components/RouteTable.vue'
import RunControl from '../components/RunControl.vue'
import RunStatus from '../components/RunStatus.vue'
import SidePanel from '../components/SidePanel.vue'
import { useClock } from '../clock'
import { holdsThree } from '../gate'
import { merge } from '../live'
import { choose, frameProps, useLive } from '../socket'
import type { Frame, IssueSeen, JournalPart, Node, Run, Tracker, Waiting } from '../types'

const props = defineProps<Frame & { run: Run | null; node: Node | null; journal: JournalPart; waiting: Waiting | null; issue?: IssueSeen | null; tracker?: Tracker }>()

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
function act(path: string, data: Record<string, unknown> = {}) {
    post('/projects/' + props.project.id + '/runs/' + props.run!.id + '/' + path, data)
}
/** What the yes of this run was to, in words. */
const texts = computed(() => (props.run && holdsThree(props.run.class, props.run.stages) ? 'the specification, the alternatives and the design' : 'the design'))
// A gate that can be read is decided in the page, after its documents; any other stop at the bottom.
const gate = computed(() => (props.run && props.waiting?.need === 'gate' ? props.waiting.gate : null))
const unshipped = computed(() => props.run?.status === 'completed' && !props.run.stages.some((s) => s.name === 'ship'))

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

/** A stage not started that the person looks at instead of a node. */
const chosen = ref<string>()
watch(
    () => props.run?.id,
    () => (chosen.value = undefined),
)
// A stage that has started since shows its node.
const stage = computed(() => props.run?.stages.find((s) => s.name === chosen.value && s.nodes.length === 0))

const connection = useLive({
    project: props.project.id,
    run: () => props.run?.id ?? '',
    request: (part) =>
        part === 'run'
            ? { only: [...frameProps, 'run', 'node', 'journal', 'waiting', 'issue'], headers: { 'X-Reel-After': String(held.value.cursor) } }
            : { only: frameProps },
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
    <AppLayout :frame="$props" :connection="connection" :run="run?.id">
        <template #title>
            <template v-if="run">
                <h1>{{ run.task }}</h1>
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

        <div v-if="!run" class="empty">
            <h2>No runs yet</h2>
            <p>Describe the work and Reel makes a task of it.</p>
            <Link class="btn" :href="'/projects/' + project.id + '/tasks/new'">New task</Link>
        </div>
        <template v-else>
            <RunStatus :run="run" :clock="clock" />
            <p v-if="run.status === 'superseded' && run.next" class="banner quiet superseded">
                <Icon name="pending" />
                <span class="banner-text">
                    {{ run.class ? 'Another run goes on with this work.' : 'This run judged the class. The work goes on in the next run.' }}
                    <Link :href="'/projects/' + project.id + '/runs/' + run.next">Open the next run</Link>
                </span>
            </p>
            <Judged :run="run" :address="'/projects/' + project.id + '/runs/'" />
            <p v-if="unshipped" class="banner quiet"><Icon name="pending" /><span class="banner-text">This route has no ship stage; nothing was sent.</span></p>
            <p v-if="run.left" class="banner quiet"><Icon name="pending" /><span class="banner-text">In the checkout: {{ run.left }}</span></p>
            <p v-if="run.approved" class="banner quiet">
                <Icon name="pending" /><span class="banner-text">{{ run.approved.by === 'reel' ? 'Reel approved ' + texts + ' itself: this run goes without stops.' : 'You approved ' + texts + '.' }}</span>
            </p>
            <!-- First, so that it is what the person sees above the question. -->
            <Design v-if="waiting?.gate" :key="[waiting.node, waiting.stop, waiting.gate.digest].join()" :gate="waiting.gate" />
            <Dock v-if="gate && waiting" inline :waiting="waiting" :run-class="run.class" :busy="busy" :pause="pauseAsked" @act="act" />
            <RouteTable :stages="run.stages" :clock="clock" :node="node?.id" :stage="stage?.name" @node="showNode" @stage="chosen = $event" />
            <AfterMerge
                v-if="run.scripts"
                :key="run.id"
                :scripts="run.scripts"
                :address="'/projects/' + project.id + '/runs/' + run.id"
                :settings="'/projects/' + project.id + '/settings'"
                :clock="clock"
            />
            <Findings v-if="run.findings?.length" :findings="run.findings" :waits="run.status === 'waiting' && run.need === 'review'" />
            <!-- Keyed by the task: an answer about one issue never stands under another. -->
            <IssueChange v-if="issue" :key="project.id + '/' + run.task" :project="project.id" :task="run.task" :issue="issue" :tracker="tracker" />
            <div class="detail">
                <NodePanel :node="node" :stage="stage" :base-commit="run.baseCommit" :run="run" :clock="clock" :busy="busy" @again="act('check-again', { left: $event })" @stop="act('stop', $event)" @hold="act('hold-merge', $event)" />
                <SidePanel :key="run.id" :events="held.events" :stages="run.stages" :older="held.older" :live="connection === 'live'" :history="run.history ?? []" @older="loadOlder" />
            </div>
        </template>

        <template #dock>
            <p v-if="refusal" class="banner fails" role="alert"><Icon name="failed" class="tone-fail" /><span class="banner-text">{{ refusal }}</span></p>
            <GateLine v-if="gate" :documents="gate.documents.length" />
            <Paused v-else-if="run && waiting?.need === 'paused'" :run="run" :waiting="waiting" :busy="busy" :clock="clock" :address="'/projects/' + project.id + '/runs/' + run.id" @act="act" />
            <Dock v-else-if="run && waiting" :pause="pauseAsked" :stopped="run.stopped" :waiting="waiting" :run-class="run.class" :busy="busy" :findings="run.findings" :address="'/projects/' + project.id + '/runs/' + run.id" @act="act" />
            <MergeAsk v-else-if="run?.asked" :asked="run.asked" :busy="busy" @answer="act('merge', $event)" />
        </template>
    </AppLayout>
</template>
