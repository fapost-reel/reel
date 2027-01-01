<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { computed, onBeforeUnmount, onMounted, ref, useId } from 'vue'
import { ask, tell, useAction } from '../actions'
import BoardSetup from '../components/BoardSetup.vue'
import Command from '../components/Command.vue'
import ConnectBare from '../components/ConnectBare.vue'
import ConnectKnowledge from '../components/ConnectKnowledge.vue'
import ConnectLimits from '../components/ConnectLimits.vue'
import ConnectMerge from '../components/ConnectMerge.vue'
import ConnectPlan from '../components/ConnectPlan.vue'
import ConnectRead from '../components/ConnectRead.vue'
import ConnectTakeBack from '../components/ConnectTakeBack.vue'
import ConnectTracker from '../components/ConnectTracker.vue'
import Icon from '../components/Icon.vue'
import LineMark from '../components/LineMark.vue'
import TrustAsk from '../components/TrustAsk.vue'
import Rail from '../components/Rail.vue'
import type { ChosenBoard } from '../boardSetup'
import { connectAt, useFolderWindow, type Limit, type Look } from '../connect'
import { forgeWords, provideForge } from '../forge'
import '../../css/queue.css'
import '../../css/connect.css'

/** Connecting a folder: choose it, see what changes, get the branch merged. */
const props = defineProps<{ path: string; startable?: string; /** Whether this Reel sets a board up. */ tracker?: boolean }>()

const typed = ref(props.path)
const look = ref<Look | null>(null)
provideForge(() => look.value?.forge ?? undefined)
/** Counts the answers, so that the parts below are made anew for each: no yes outlives its plan. */
const shown = ref(0)
const reading = ref(false)
const failed = ref('')
const connecting = ref(false)
const refusal = ref('')
const field = useId()
const { choosing, failed: windowFailed, choose } = useFolderWindow((chosen) => void (typed.value = chosen))
const add = useAction()
/** Said above the folder as it is shown after its connection was taken back. */
const took = ref(false)

let asked = 0
const gone = new AbortController()
onBeforeUnmount(() => {
    asked++
    gone.abort()
})

/** A folder without Jig has a step more: what an agent says about it. */
const bare = ref(false)
/** The plan the person went on from. The documents stand behind it: a yes to them is a yes to it too, so
 *  another plan is shown first. */
const met = ref('')
const agent = ref(false)
/** The question before a connection is taken back from beside the question about trust. */
const takingBack = ref(false)
/** The answers on the documents of the look that is shown. */
const decided = ref(new Map<string, boolean>())

/** The board chosen for the cards of the folder at of, which goes with every look at it and with its connection. */
const board = ref<ChosenBoard | null>(null)
let of = ''
/** Whether the setup stands in place of the plan. Once opened it is kept, so that a change goes on from where it was left. */
const setting = ref(false)
const opened = ref(false)
/** Why the setup could not begin. */
const barred = ref('')
const setUp = () => void (setting.value = opened.value = true)
function lookWith(chosen: ChosenBoard | null) {
    board.value = chosen
    setting.value = false
    void read(look.value!.path)
}
function bar(reason: string) {
    barred.value = reason
    setting.value = opened.value = false
}

/** What the forge does not allow. It may be slow to say so, so the folder is shown without it, and nothing waits for it. */
const barring = ref<Limit[]>([])
const asking = ref(false)
let asks = 0
const limits = computed(() => [...(look.value?.limits ?? []), ...barring.value])
async function askLimits(account = '') {
    const mine = ++asks
    const path = encodeURIComponent(look.value!.path)
    barring.value = []
    asking.value = true
    let got: Limit[]
    try {
        got = (await ask<{ limits: Limit[] }>(`/connect/limits?path=${path}&account=${encodeURIComponent(account)}`)).limits
    } catch {
        got = [{ what: 'Sending the work', why: 'Reel does not answer, so the server was not asked.', way: '', unknown: true }]
    }
    if (mine !== asks) return
    barring.value = got
    asking.value = false
}
const askedOf = computed(() => (asking.value ? (look.value?.forge?.service ?? 'the forge') : ''))

function show(got: Look) {
    look.value = got
    shown.value++
    // A folder that can neither be connected nor added has nothing to warn of, and one without a yes is asked nothing about.
    if (got.state !== 'trust' && (got.state !== 'refused' || got.add)) void askLimits()
    else {
        asks++
        barring.value = []
        asking.value = false
    }
    decided.value = new Map()
    bare.value = got.plan?.bare ?? got.branch?.bare ?? bare.value
}

const proposed = computed(() => look.value?.reading?.documents.length ? look.value.reading : null)
const view = computed(() => {
    if (look.value?.state !== 'plan' || !look.value.plan) return ''
    if (setting.value) return 'board'
    if (!look.value.plan.bare) return 'jig'
    if (agent.value) return 'read'
    return proposed.value && met.value === look.value.plan.digest ? 'knowledge' : 'bare'
})

async function read(path: string) {
    if (!path.trim()) return
    const mine = ++asked
    if (path !== look.value?.path) {
        bare.value = false
        met.value = ''
    }
    if (path !== of) {
        board.value = null
        setting.value = opened.value = false
    }
    barred.value = ''
    agent.value = false
    reading.value = true
    took.value = false
    failed.value = ''
    refusal.value = ''
    add.refusal.value = ''
    try {
        const got = await (board.value ? tell<Look>('/connect/look', gone.signal, { path, tracker: board.value }) : ask<Look>('/connect/look?path=' + encodeURIComponent(path)))
        if (mine !== asked) return
        show(got)
        // A project of the list has a setup of its own.
        if (got.project) board.value = null
        else if (props.tracker && got.path !== of && got.state === 'plan' && got.place?.state === 'asked') setUp()
        of = got.path
        typed.value = got.path
        // A reload looks at the same folder.
        window.history.replaceState(window.history.state, '', connectAt(got.path))
    } catch {
        if (mine !== asked) return
        look.value = null
        failed.value = 'Reel does not answer, so the folder could not be read. Look again.'
    } finally {
        if (mine === asked) reading.value = false
    }
}
onMounted(() => void read(props.path))

async function connect(yes: string[], decisions: { path: string; digest: string; accept: boolean }[] = []) {
    const plan = look.value?.plan
    if (!plan || connecting.value) return
    connecting.value = true
    refusal.value = ''
    try {
        const got = await tell<Look>('/connect', gone.signal, { path: look.value!.path, base: plan.base, digest: plan.digest, yes, ...(plan.bare && { decisions }), ...(plan.board && { tracker: board.value }) })
        // An answer with no state is a press that did nothing: the plan stays.
        if (got.state) {
            agent.value = false
            show(got)
        } else refusal.value = got.error
    } catch {
        if (!gone.signal.aborted) refusal.value = 'Reel does not answer, so it is not known whether the commit was made. Reload the page.'
    } finally {
        connecting.value = false
    }
}

async function taken() {
    await read(look.value!.path)
    took.value = !!look.value
}

const addIt = () => add.post('/projects', { path: look.value!.path })

const asksTracker = computed(() => !!props.tracker && !look.value?.project)

const form = computed(() => !reading.value && (!look.value || look.value.state === 'refused'))
const step = computed(() => {
    const state = reading.value ? undefined : look.value?.state
    if (!state || state === 'refused' || state === 'trust') return 0
    if (view.value === 'read' || view.value === 'knowledge') return 2
    return state === 'plan' || state === 'connected' || state === 'pull' ? 1 : steps.value.length - 1
})
const steps = computed(() => (bare.value ? ['Folder', 'What changes', 'Knowledge', 'Merge'] : ['Folder', 'What changes', 'Merge']))
</script>

<template>
    <div class="shell">
        <Rail />
        <main class="main">
            <header class="top"><div class="title"><h1>Connect project</h1><LineMark /></div><Link href="/" class="btn ghost">Leave</Link></header>
            <nav class="cn-steps" aria-label="Steps">
                <span v-for="(name, at) in steps" :key="name" :aria-current="at === step ? 'step' : undefined">{{ at + 1 }} {{ name }}</span>
            </nav>
            <p v-if="took && !reading" class="cn-lead" role="status">The connection was taken back. {{ look?.add ? 'You can connect the folder again, or add it without changing it.' : 'You can connect the folder again.' }}</p>
            <p v-if="reading" class="cn-lead c2" role="status">Reading the folder</p>
            <div v-else-if="form" class="content">
                <p v-if="look" class="banner fails" role="alert">
                    <Icon name="failed" class="tone-fail" />
                    <span class="banner-text"><b>{{ look.path }} cannot be connected yet.</b> Nothing was changed.</span>
                </p>
                <form class="cn-form" @submit.prevent="read(typed)">
                    <template v-if="look">
                        <p>{{ look.error }}</p>
                        <template v-if="look.noRepository">
                            <p>Reel works on commits, so the folder needs a repository first. Look at what goes into it: keys and passwords do not belong there. In the folder:</p>
                            <Command text="git init -b main" />
                            <p class="c2">Then list in <code>.gitignore</code> what is to stay out, and make the first commit.</p>
                        </template>
                    </template>
                    <div class="folder">
                        <label class="c3" :for="field">Folder of the repository</label>
                        <!-- Not a type of "text": a password manager takes a form with one such field for a sign-in, whatever autocomplete says. -->
                        <input :id="field" v-model="typed" type="search" role="textbox" name="folder" class="field" placeholder="~/code/app" autocomplete="off" spellcheck="false" />
                        <button type="button" class="btn" :disabled="choosing" @click="choose">{{ choosing ? 'Choosing' : 'Choose…' }}</button>
                    </div>
                    <p v-if="windowFailed" class="tone-fail" role="alert">{{ windowFailed }}</p>
                    <p v-if="failed" class="tone-fail" role="alert">{{ failed }}</p>
                    <p v-if="add.refusal.value" class="tone-fail" role="alert">{{ add.refusal.value }}</p>
                    <div class="actions">
                        <button type="submit" class="btn primary" :disabled="!typed.trim()">{{ look || failed ? 'Look again' : 'Look at the folder' }}</button>
                        <button v-if="look?.add" type="button" class="btn" :disabled="add.busy.value" @click="addIt">{{ add.busy.value ? 'Adding' : 'Add without changing it' }}</button>
                    </div>
                </form>
                <ConnectLimits v-if="look" :limits="limits" :asking="askedOf" />
            </div>
            <div v-else-if="look?.state === 'trust'" class="content">
                <div class="cn-form">
                    <TrustAsk :key="look.path" :project="look.project" :path="look.path" :address="look.address" :trust="look.trust ?? ''" @answered="read(look.path)" />
                    <p v-if="add.refusal.value" class="tone-fail" role="alert">{{ add.refusal.value }}</p>
                    <template v-if="look.branch">
                        <p>The branch <code>reel/attach</code> of a connection waits. It can be taken back without a yes.</p>
                        <div class="actions"><button type="button" class="btn" @click="takingBack = true">Take it back</button></div>
                        <ConnectTakeBack v-if="takingBack" :look="look" @close="takingBack = false" @taken="takingBack = false; taken()" />
                    </template>
                    <div v-if="look.trust === 'no' && look.add" class="actions">
                        <button type="button" class="btn" :disabled="add.busy.value" @click="addIt">{{ add.busy.value ? 'Adding' : 'Add to the list, not trusted' }}</button>
                    </div>
                </div>
            </div>
            <ConnectPlan
                v-else-if="view === 'jig'" :key="shown" :name="look!.name" :plan="look!.plan!" :moved="look!.moved" :request="forgeWords(look!.forge ?? undefined).request"
                :refusal="refusal || add.refusal.value" :busy="connecting" :add="look!.add" :adding="add.busy.value" @connect="connect" @add="addIt"
            >
                <ConnectLimits :limits="limits" :asking="askedOf" />
                <ConnectTracker v-if="asksTracker" :plan="look!.plan!" :place="look!.place" :barred="barred" @set="setUp" @leave="lookWith(null)" @again="lookWith(board)" />
            </ConnectPlan>
            <ConnectRead
                v-else-if="view === 'read'" :path="look!.path" :proposed="!!proposed" :busy="connecting" :refusal="refusal"
                @ready="read(look!.path)" @stopped="read(look!.path)" @without="connect([])"
            />
            <ConnectKnowledge
                v-else-if="view === 'knowledge'" :key="'k' + shown" :plan="look!.plan!" :reading="proposed!" :moved="look!.moved" :refusal="refusal" :busy="connecting"
                :unavailable="startable ?? ''" :decided="decided" @connect="connect([], $event)" @discuss="agent = true" @changes="met = ''"
            />
            <ConnectBare
                v-else-if="view === 'bare'" :key="'b' + shown" :name="look!.name" :plan="look!.plan!" :moved="look!.moved" :request="forgeWords(look!.forge ?? undefined).request"
                :refusal="refusal || add.refusal.value" :busy="connecting" :add="look!.add" :adding="add.busy.value" :unavailable="startable ?? ''" :proposed="!!proposed"
                @connect="connect" @add="addIt" @read="met = look!.plan!.digest; agent = true" @documents="met = look!.plan!.digest"
            >
                <ConnectLimits :limits="limits" :asking="askedOf" />
                <ConnectTracker v-if="asksTracker" :plan="look!.plan!" :place="look!.place" :barred="barred" @set="setUp" @leave="lookWith(null)" @again="lookWith(board)" />
            </ConnectBare>
            <ConnectMerge v-else-if="look && view !== 'board'" :key="'m' + shown" :look="look" :adding="add.busy.value" :refusal="add.refusal.value" @again="read(look.path)" @add="addIt" @taken="taken" @chosen="askLimits">
                <ConnectLimits :limits="limits" :asking="askedOf" />
            </ConnectMerge>
            <div v-if="opened" v-show="view === 'board' && !reading" class="content">
                <div class="cn-lead"><h2>A board for {{ look?.name }}</h2></div>
                <section class="cn-board" aria-label="Tracker"><BoardSetup :folder="look?.path" @close="lookWith(board)" @put="lookWith" @barred="bar" /></section>
            </div>
        </main>
    </div>
</template>
