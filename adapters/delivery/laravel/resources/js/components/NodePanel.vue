<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useForge } from '../forge'
import { duration, money, named } from '../format'
import { lack } from '../levels'
import { execution } from '../status'
import type { Node, Run, Stage } from '../types'
import Artifact from './Artifact.vue'
import NodeAttempts from './NodeAttempts.vue'
import FaultReport from './FaultReport.vue'
import HoldMerge from './HoldMerge.vue'
import NodeInputs from './NodeInputs.vue'
import NoData from './NoData.vue'
import Status from './Status.vue'
import StopStage from './StopStage.vue'

/** A node, or a stage that was not started. */
const props = defineProps<{ project?: string; node: Node | null; stage?: Stage; baseCommit: string; run?: Run; clock?: number; busy?: boolean; talking?: boolean }>()
const emit = defineEmits<{ again: [left: number]; stop: [data: Record<string, unknown>]; hold: [data: Record<string, unknown>]; discuss: [node: string] }>()
const forge = useForge()

/** The stop this node can be given: that of the attempt at work on it. */
const stoppable = computed(() => (props.run?.stoppable && props.run.stoppable.node === props.node?.id ? props.run.stoppable : null))

// A merge can be held while it is waited for or Reel is to look again, and not while the person is asked about it.
const looks = computed(() => !!props.run?.merge?.left && !!props.run.pullLeft?.looks)
const holdable = computed(() => looks.value || merge.value !== '' && props.run?.status === 'completed' && !props.run.merge && !props.run.held && !props.run.asked && !!props.run.mergeSince)

// What did not run here of a merge nobody is asked about, on the node the merge is told at.
const unchecked = computed(() => (merge.value ? (props.run?.unchecked ?? []) : []))

// Where the wait for a merge stands, on the node that opened the pull request, and how a pull request
// ended that Reel does not merge. Merged is not accepted, so nothing here has the colour of that.
const merge = computed(() => {
    const run = props.run
    if (!run || props.node?.stage !== 'ship' || !props.node.output?.pull?.number) return ''
    // An end nobody could ask about is not said as a certain one.
    if (run.merge?.reason.startsWith('it may have been merged: ')) return 'I' + run.merge.reason.slice(1)
    // How that one ended is on the page of the next run.
    if (run.merge?.next) return `The next run goes on with this ${forge.value.request}`
    if (run.merge?.task === 'waits') return 'Merged. Reel closes its task once no session of Jig works on it and you trust the project.'
    if (run.merge?.task === 'open') return `Merged. Reel left its task open: ${run.merge.why}. If that is settled and the task is still open, close it in Jig.`
    if (run.merge) return run.merge.merged ? 'Merged' : 'Not merged: ' + run.merge.reason
    if (run.reach !== 'merge') return ''
    if (run.held) return `You asked not to merge. Asking ${forge.value.service} how the ${forge.value.request} stands.`
    const missing = lack(run.own)
    // While it is the person who is waited for, no time runs.
    if (run.asked) return (missing ? `The checks on ${forge.value.service} passed, but ${missing}.` : 'The checks passed.') + ' It waits for your answer before the merge.'
    if (run.status !== 'completed' || !run.mergeSince) return ''
    const waited = duration(Math.max(0, (props.clock ?? Date.parse(run.readAt)) - Date.parse(run.mergeSince)))
    // An autopilot run asks too where the version is raised, or may be, and where Reel did not check the work.
    const { known, file } = props.node.output.pull.version
    if (((run.mode === 'manual' && !run.oneYes) || !known || file || (missing && run.mode !== 'free')) && !run.allowed) return 'Waiting for the checks, ' + waited + '. Then it asks you before the merge.'
    return 'Waiting for the checks to merge, ' + waited
})

/** A node with an attempt that failed can be reported. */
const failed = computed(() => !!props.node?.attempts.some((a) => a.status === 'failed'))

const tabs = ['Inputs', 'Output', 'Attempts'] as const
type Tab = (typeof tabs)[number]
const chosen = ref<Tab>()
watch(
    () => props.node?.id,
    () => (chosen.value = undefined),
)
// Without a choice: what the node made, or how it is getting on.
const tab = computed<Tab>(() => chosen.value ?? (props.node?.output ? 'Output' : 'Attempts'))
</script>

<template>
    <section class="node" aria-label="Node">
        <template v-if="stage">
            <h2>
                <Status :said="execution(stage.before ? 'completed' : 'pending')" wordless />{{ stage.name }}
                {{ stage.before ? 'was done in the run before' : 'has not started' }}
            </h2>
            <dl class="pairs">
                <dt>Reads</dt>
                <dd>{{ forge.kind(stage.reads.join(', ')) || 'nothing' }}</dd>
                <dt>Writes</dt>
                <dd>{{ forge.kind(stage.writes) }}</dd>
                <dt>Executor</dt>
                <dd>{{ named(stage.executor) }}</dd>
            </dl>
        </template>
        <template v-else-if="node">
            <div class="node-head">
                <h2>{{ node.stage }}</h2>
                <Status :said="execution(node.status)" />
                <button v-if="node.discuss && !stoppable" type="button" class="btn" :disabled="!!node.discuss.no || busy || talking" @click="emit('discuss', node.id)">Discuss</button>
                <div class="seg" role="group" aria-label="Show">
                    <button v-for="t in tabs" :key="t" type="button" :aria-pressed="tab === t" @click="chosen = t">{{ t }}</button>
                </div>
            </div>
            <div v-if="stoppable" class="node-actions">
                <StopStage :stage="node.stage" :attempt="stoppable.attempt" :asked="stoppable.asked" :busy="!!busy" @stop="emit('stop', $event)" />
                <button v-if="node.discuss" type="button" class="btn" :disabled="!!node.discuss.no || busy || talking" @click="emit('discuss', node.id)">Discuss</button>
            </div>
            <p v-if="node.discuss?.no" class="c3">{{ node.discuss.no }}</p>
            <dl v-if="node.discuss?.talks" class="sum talk-cost">
                <dt>Conversations</dt>
                <dd>
                    <NoData v-if="node.discuss.cost === null" why="The agent's program told no cost of them" />
                    <template v-else>{{ money(node.discuss.cost) }}<span class="c3"> estimated</span></template>
                </dd>
            </dl>
            <p v-if="merge" class="merge" role="status">{{ merge }}</p>
            <div v-if="unchecked.length" class="c2">
                <p>Not run here. Reel does not know whether CI ran all of it.</p>
                <ul>
                    <li v-for="name in unchecked" :key="name"><code>{{ name }}</code></li>
                </ul>
            </div>
            <HoldMerge v-if="holdable" :key="run!.id" :busy="!!busy" @hold="emit('hold', $event)" />
            <template v-if="merge && run?.merge?.left">
                <p class="c2">{{ looks ? run.pullLeft!.do : 'Reel can look at it again and merge it by the same rules, as long as the branch holds the commit Reel sent or made.' }}</p>
                <div class="actions">
                    <button type="button" class="btn" :disabled="busy" @click="emit('again', run.merge.left)">Check again</button>
                </div>
            </template>
            <NodeInputs v-if="tab === 'Inputs'" :key="node.id" :node="node" :base-commit="baseCommit" />
            <template v-else-if="tab === 'Output'">
                <Artifact v-if="node.output" :artifact="node.output" />
                <p v-else-if="node.status === 'running'" class="c2">The output appears when the attempt is finished.</p>
                <p v-else class="c2">No output.</p>
            </template>
            <NodeAttempts v-else :node="node" :project="project" />
            <FaultReport v-if="project && failed" :key="node.id" :project="project" :node="node.id" />
        </template>
        <p v-else class="c2">No node yet.</p>
    </section>
</template>
