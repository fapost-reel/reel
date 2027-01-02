<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { minutes, moment } from '../format'
import { asked, saidBy } from '../status'
import { stopSentences } from '../stops'
import { causeChoices } from '../history'
import type { DocumentKind, Finding, Proposal, Question, Said, Talk, Waiting } from '../types'
import CancelAsk from './CancelAsk.vue'
import Dropdown from './Dropdown.vue'
import GateAsk from './GateAsk.vue'
import Icon from './Icon.vue'
import NoData from './NoData.vue'
import Outcome from './Outcome.vue'
import SendPreview from './SendPreview.vue'

/** What the run waits for the person to decide, and the ways to decide it. */
// address is the run's, where what it would send is asked for.
// draft: an agent's draft of the answers, or its proposal to send.
// away: its tab is not the one that is shown, so no key may answer here.
// pause: a pause that was asked for and is honoured after the answer. stopped: who stopped the stage.
const props = defineProps<{ waiting: Waiting; runClass: string; busy: boolean; address?: string; findings?: Finding[]; away?: boolean; pause?: boolean; stopped?: Said | null; talk?: Talk | null; talking?: boolean; unread?: DocumentKind[]; draft?: Proposal | null }>()
const emit = defineEmits<{ act: [path: string, data: Record<string, unknown>]; discuss: [node: string, stage: string]; read: [document: DocumentKind]; dismiss: [proposal: Proposal] }>()

/** The run waits for the word on the class the agent judged; it has none of its own yet. */
const unjudged = computed(() => props.waiting.need === 'class' && !props.runClass)
const others = computed(() => (props.waiting.classes ?? []).filter((c) => c !== props.waiting.raised))

// What a verification could not prove here: no fault, so another verification comes first.
const unproven = computed(() => (props.waiting.need === 'verification' ? (props.waiting.unproven ?? []) : []))
/** Whether to continue on a newer commit stands before a repair, and why. */
const fresh = computed(() => (props.waiting.need === 'verification' ? (props.waiting.fresh ?? '') : ''))
const freshFirst = computed(() => ({ '': '', offered: '',
    old: 'These checks are red without your change too. Sending it back will not mend them. Once the default branch is mended, continue on it.',
    author: 'The author found nothing to repair. If the fault is elsewhere, mend it on the default branch, then continue on it.',
})[fresh.value])
/** The task the run waits for, as the verification is what holds it. */
const mending = computed(() => (props.waiting.need === 'verification' ? (props.waiting.breakage ?? null) : null))
/** What this very verification is red on is mended: a task named at an earlier one says nothing of it. */
const mended = computed(() => !!fresh.value && !!mending.value?.merged && !mending.value.earlier)
/** The one button that leads on from here. */
const first = computed(() => (freshFirst.value || mended.value ? 'fresh' : unproven.value.length || props.waiting.lowered ? 'repeat' : 'rework'))
const pressed = ref('')
// Offered again while nobody works on the task: its run ended, or it waits in a queue nobody takes from.
const filing = computed(() => {
    const task = mending.value
    if (!fresh.value || (task && !task.earlier && (task.merged || task.open))) return ''
    return (props.address ?? '').replace(/\/runs\/([^/]*)$/, '/tasks/new?breakage=$1')
})
const runAt = (run: string) => (props.address ?? '').replace(/[^/]*$/, run)
const settings = computed(() => (props.address ?? '').replace(/\/runs\/.*$/, '/settings'))

// One sentence for each need of the domain.
const sentence = computed(() => {
    const stage = props.waiting.stage || 'this stage'
    const sentences: Record<string, string> = {
        ...stopSentences(stage, { reReview: props.waiting.reReview, unproven: !!(unproven.value.length || props.waiting.lowered) }),
        class: unjudged.value
            ? props.waiting.raised ? 'The agent judges this task ' + props.waiting.raised + '.' : ''
            : stage + (props.waiting.lower ? ' asks to lower' : ' raised') + ' the class of the task' + (props.waiting.raised ? ' to ' + props.waiting.raised : '') + '.',
        unknown: props.waiting.cancel
            ? 'You asked to cancel this run, and nobody knows how its last attempt ended.'
            : 'Nobody knows how the last attempt of ' + stage + ' ended.',
        gate: !props.waiting.gate
            ? ''
            : props.waiting.gate.documents.length > 1
              ? 'Read the specification, the alternatives and the design, then approve all three or send them back.'
              : 'Read the design, then approve it or send it back.',
        send: 'Look at what goes out before it is sent.',
        stopped: asked(props.stopped) + ' stopped ' + stage + '.',
    }
    // A stage that goes round in circles has attempts left, and its reason says so.
    if (foreign.value || (props.waiting.need === 'attempts' && props.waiting.reason.startsWith('going in circles: '))) return ''
    return sentences[props.waiting.need] ?? ''
})

// The same stage would be refused again: the reason says what to do (nodes.ForeignStop).
const foreign = computed(() => props.waiting.need === 'attempts' && props.waiting.reason.startsWith("somebody else's commit"))

// What a person may dismiss at this stop, and the reason typed for each.
const blocking = computed(() => (props.waiting.need === 'review' && props.waiting.reReview ? (props.findings ?? []).filter((f) => f.blocks) : []))
// The scripts of the project a person may set aside, at this stop.
const scripts = computed(() => (props.waiting.need === 'verification' || props.waiting.need === 'hooks' ? (props.waiting.hooks ?? []) : []))
const reasons = ref<Record<string, string>>({})
const given = (id: string) => (reasons.value[id] ?? '').trim()
/** Why the change is sent back; nothing until the person says. */
const cause = ref('')
// The questions say it themselves when they are shown.
const said = computed(() => (props.waiting.need === 'question' && props.waiting.questions.length ? '' : sentence.value))
// The engine gives the need itself as the reason when it has no more to say.
// The list and the advice say what a reason for work not proven says.
const more = computed(() => (props.waiting.reason === props.waiting.need || props.waiting.stillRuns || unproven.value.length ? '' : props.waiting.reason))
// An unknown outcome of which the record holds no cause says so.
const unsaid = computed(() => props.waiting.need === 'unknown' && props.waiting.reason === props.waiting.need && !props.waiting.stillRuns)

// The choice of each question: the number of an option, or the person's own words.
const chosen = ref<Record<string, number | 'own'>>({})
const own = ref<Record<string, string>>({})
/** The question the digits choose in. */
const active = ref(0)
let touched = false
function fill() {
    chosen.value = {}
    own.value = {}
    for (const q of props.waiting.questions) {
        const drafted = props.draft?.answers.find((a) => a.id === q.id)?.choice
        const option = q.options.indexOf(drafted ?? q.recommended)
        chosen.value[q.id] = drafted !== undefined && option < 0 ? 'own' : option
        if (chosen.value[q.id] === 'own') own.value[q.id] = drafted!
    }
}

// Another stop asks anew; the same stop, read again, keeps what the person chose.
watch(
    () => [props.waiting.node, props.waiting.stop, props.waiting.questions.map((q) => q.id).join()].join(),
    () => {
        touched = false
        fill()
        reasons.value = {}
        cause.value = ''
        active.value = 0
    },
    { immediate: true },
)
// A draft that arrives under what the person chose or typed does not take its place.
watch(
    () => JSON.stringify(props.draft?.answers),
    () => {
        if (!touched) fill()
    },
)

const answerTo = (q: Question) => {
    const choice = chosen.value[q.id]
    return choice === 'own' ? (own.value[q.id] ?? '').trim() : (q.options[choice as number] ?? '')
}
const complete = computed(() => props.waiting.questions.every((q) => answerTo(q) !== ''))

/** The stop the page shows. */
const standing = computed(() => props.waiting.node + ' ' + props.waiting.stop)

function send(path: string, data: Record<string, unknown> = {}) {
    if (props.busy) return
    pressed.value = path
    emit('act', path, { node: props.waiting.node, stop: props.waiting.stop, ...data })
}

function dismiss(finding: string) {
    if (given(finding)) send('dismiss', { finding, reason: given(finding) })
}

function setAside(script: { gate: string; path: string }) {
    const reason = given(script.gate + ' ' + script.path)
    if (reason) send('waive', { gate: script.gate, path: script.path, reason })
}

// Nothing of the reason is required: the press is the word.
function accept(what: string) {
    send('criterion', { what, remark: given('criterion ' + what) })
}

function answer() {
    if (props.waiting.questions.length && complete.value) send('answer', { answers: props.waiting.questions.map((q) => ({ id: q.id, choice: answerTo(q) })) })
}

function choose(question: number, option: number) {
    touched = true
    chosen.value[props.waiting.questions[question].id] = option
    active.value = question
}

function write(question: number) {
    touched = true
    const q = props.waiting.questions[question]
    chosen.value[q.id] = own.value[q.id]?.trim() ? 'own' : q.options.indexOf(q.recommended)
    active.value = question
}

// Digits choose, Enter answers, unless the person is busy with something else on the page.
function key(event: KeyboardEvent) {
    if (props.away || !props.waiting.questions.length) return
    if (event.defaultPrevented || event.repeat || event.isComposing || event.metaKey || event.ctrlKey || event.altKey) return
    const at = event.target instanceof Element ? event.target : null
    if (at?.closest('input, textarea, select, [contenteditable]') || document.querySelector('[role="dialog"]')) return
    if (event.key === 'Enter') {
        // Another button or link does its own.
        if (at?.closest('button, a') && !at.closest('.option')) return
        event.preventDefault()
        answer()
        return
    }
    const option = Number(event.key) - 1
    const q = props.waiting.questions[active.value]
    if (!/^[1-9]$/.test(event.key) || !q || option >= q.options.length) return
    event.preventDefault()
    choose(active.value, option)
    active.value = Math.min(active.value + 1, props.waiting.questions.length - 1)
}
onMounted(() => window.addEventListener('keydown', key))
onBeforeUnmount(() => window.removeEventListener('keydown', key))
</script>

<template>
    <section class="dock" aria-label="Your decision">
        <p class="dock-kicker tone-wait"><Icon name="waiting" />Waiting for you<template v-if="waiting.stage"> at {{ waiting.stage }}</template></p>
        <p v-if="waiting.error" class="tone-fail">{{ waiting.error }}</p>
        <p v-if="said"><b>{{ said }}</b></p>
        <p v-if="more" class="c2">{{ more }}</p>
        <p v-else-if="unsaid" class="c2">Why it stopped: <NoData why="The record does not say why." /></p>
        <template v-if="unproven.length">
            <ul class="dismissals">
                <li v-for="(u, i) in unproven" :key="i">
                    <p><b>{{ u.what }}</b>: <span class="c2">{{ u.why }}</span></p>
                    <p v-if="u.accepted" class="c2">You accepted this. {{ u.words }}</p>
                    <div v-else class="dismissal">
                        <input
                            v-model="reasons['criterion ' + u.what]"
                            type="text"
                            class="field"
                            maxlength="1000"
                            :aria-label="'Why ' + u.what + ' is enough'"
                            placeholder="Why it is enough (optional)"
                            :disabled="busy"
                            @keydown.enter.prevent="!$event.isComposing && !$event.repeat && accept(u.what)"
                        />
                        <button type="button" class="btn" :disabled="busy" @click="accept(u.what)">Enough for me, I accept</button>
                    </div>
                </li>
            </ul>
            <p v-if="waiting.advice" class="c2">{{ waiting.advice }} <Link v-if="waiting.ports" :href="settings">Open the settings</Link></p>
            <p class="c2">A criterion that is not needed is withdrawn in "Discuss" at this step: the stage runs again and follows it.</p>
        </template>
        <p v-if="waiting.why" class="c2">{{ waiting.why }}</p>
        <p v-if="waiting.cancel" class="c2">{{ saidBy(waiting.cancel, minutes(Date.parse(waiting.cancel.at))) }}</p>
        <template v-if="waiting.need === 'stopped'">
            <p v-if="stopped" class="c2">{{ saidBy(stopped, minutes(Date.parse(stopped.at))) }}</p>
            <p class="c2">Its process has ended. The files it changed are still there.</p>
        </template>
        <p v-if="pause" class="c2">A pause is requested: after your answer the run pauses.</p>
        <p v-if="unjudged && waiting.raised && !waiting.higher && !waiting.error">
            There is no route for {{ waiting.raised }} in this project yet, so nothing was started. Choose another class or cancel the run.
        </p>

        <div v-if="draft" :id="'proposal-' + draft.id" class="proposal">
            <p class="c2">{{ draft.kind === 'answer' ? 'An agent drafted the answer' : 'An agent proposes to send it' }} ({{ draft.client }}), {{ moment(draft.madeAt) }}.<template v-if="draft.kind === 'answer'"> Edit it before you answer.</template></p>
            <p>{{ draft.reason }}</p>
            <button type="button" class="btn small" :disabled="busy" @click="emit('dismiss', draft)">Dismiss {{ draft.kind === 'answer' ? 'the draft' : 'the proposal' }}</button>
        </div>
        <template v-if="waiting.questions.length">
            <div v-for="(q, n) in waiting.questions" :key="waiting.stop + q.id" class="question" :class="{ active: waiting.questions.length > 1 && n === active }">
                <h2>{{ q.text }}</h2>
                <ol class="options">
                    <li v-for="(option, i) in q.options" :key="i">
                        <button type="button" class="option" :aria-pressed="chosen[q.id] === i" :disabled="busy" @click="choose(n, i)">
                            <span class="c3">{{ i + 1 }}.</span>
                            <span>
                                <b>{{ option }}</b>
                                <span v-if="option === q.recommended" class="c2 why">Recommended: {{ q.reason }}</span>
                            </span>
                        </button>
                    </li>
                </ol>
                <input
                    v-model="own[q.id]"
                    type="text"
                    class="field own"
                    :class="{ chosen: chosen[q.id] === 'own' }"
                    :aria-label="'Your own answer to: ' + q.text"
                    placeholder="Or your own answer"
                    :disabled="busy"
                    @input="write(n)"
                    @focus="active = n"
                    @keydown.enter.prevent="!$event.isComposing && !$event.repeat && answer()"
                />
            </div>
            <div class="actions">
                <button type="button" class="btn primary" :disabled="busy || !complete" @click="answer">Answer</button>
            </div>
        </template>

        <GateAsk
            v-else-if="waiting.need === 'gate' && waiting.gate"
            :key="[waiting.node, waiting.stop, waiting.gate.digest].join()"
            :gate="waiting.gate"
            :busy="busy"
            :agreement="talk?.draft ?? null"
            :agreed-at="talk?.ended ?? ''"
            :talking="!!talking"
            @discuss="(node, stage) => emit('discuss', node, stage)"
            @approve="(digest) => send('approve', { digest })"
            :unread="unread"
            @read="emit('read', $event)"
            @answer="send('design-answer', $event)"
            @cancel="send('cancel', $event)"
        />
        <!-- Another stop asks anew; a refresh of the same one keeps what was read. -->
        <SendPreview
            v-else-if="waiting.need === 'send'"
            :key="standing"
            :address="address ?? ''"
            :node="waiting.node"
            :stop="waiting.stop"
            :busy="busy"
            @send="(digest, merge) => send('send', { digest, merge })"
            @leave="(documents) => send('leave-out', { documents })"
            @back="(kind, words, cause) => send('send-back', { kind, words, cause })"
            @cancel="send('cancel', $event)"
        />
        <div v-else-if="unjudged" class="actions">
            <button v-if="waiting.higher && waiting.raised" type="button" class="btn primary" :disabled="busy" @click="send('class', { class: waiting.raised })">Go on as {{ waiting.raised }}</button>
            <button v-for="c in others" :key="c" type="button" class="btn" :disabled="busy" @click="send('class', { class: c })">Start as {{ c }}</button>
            <CancelAsk :key="standing" :busy="busy" @cancel="send('cancel', $event)" />
        </div>
        <div v-else-if="waiting.need === 'class'" class="actions">
            <button v-if="waiting.higher" type="button" class="btn primary" :disabled="busy" @click="send('class', { raise: true })">Start again as {{ waiting.raised }}</button>
            <button type="button" class="btn" :class="{ primary: !waiting.higher }" :disabled="busy" @click="send('class', { raise: false })">Continue as {{ runClass }}</button>
            <CancelAsk :key="standing" :busy="busy" @cancel="send('cancel', $event)" />
        </div>
        <template v-else-if="waiting.need === 'review' && waiting.reReview">
            <ul v-if="blocking.length" class="dismissals">
                <li v-for="f in blocking" :key="f.id">
                    <p><b>{{ f.id }}</b> <span class="tag">{{ f.severity }}</span> <code v-if="f.where !== '-'">{{ f.where }}</code> {{ f.summary }}</p>
                    <div class="dismissal">
                        <input
                            v-model="reasons[f.id]"
                            type="text"
                            class="field"
                            maxlength="1000"
                            :aria-label="'Why ' + f.id + ' is dismissed'"
                            placeholder="Why it is not a problem"
                            :disabled="busy"
                            @keydown.enter.prevent="!$event.isComposing && !$event.repeat && dismiss(f.id)"
                        />
                        <button type="button" class="btn" :disabled="busy || !given(f.id)" @click="dismiss(f.id)">Dismiss</button>
                    </div>
                </li>
            </ul>
            <Dropdown v-model="cause" :options="causeChoices()" label="Why it is sent back" placeholder="Why is it sent back?" :disabled="busy" />
            <div class="actions">
                <button type="button" class="btn primary" :disabled="busy || !cause" @click="send('rework', { cause })">Send back to implement</button>
                <CancelAsk :key="standing" :busy="busy" @cancel="send('cancel', $event)" />
            </div>
        </template>
        <template v-else-if="['verification', 'review', 'hooks'].includes(waiting.need)">
            <ul v-if="scripts.length" class="dismissals">
                <li v-for="s in scripts" :key="s.gate + ' ' + s.path">
                    <p><code>{{ s.path }}</code> <span class="tag">{{ s.gate }}</span></p>
                    <div class="dismissal">
                        <input
                            v-model="reasons[s.gate + ' ' + s.path]"
                            type="text"
                            class="field"
                            maxlength="1000"
                            :aria-label="'Why ' + s.path + ' is set aside'"
                            placeholder="Why it does not hold for this task"
                            :disabled="busy"
                            @keydown.enter.prevent="!$event.isComposing && !$event.repeat && setAside(s)"
                        />
                        <button type="button" class="btn" :disabled="busy || !given(s.gate + ' ' + s.path)" @click="setAside(s)">Set aside</button>
                    </div>
                </li>
            </ul>
            <p v-if="freshFirst && !mended">{{ freshFirst }}</p>
            <p v-if="mending?.merged">{{ mending.task }} is merged<template v-if="mended">: continue on fresh main</template>.</p>
            <p v-else-if="mending">Waits for <Link v-if="mending.run" :href="runAt(mending.run)">{{ mending.task }}</Link><template v-else>{{ mending.task }}</template>.</p>
            <p v-if="busy && pressed === 'fresh'" class="c2" role="status">Preparing a tree on the fresh default branch</p>
            <Dropdown v-model="cause" :options="causeChoices()" label="Why it is sent back" placeholder="Why is it sent back?" :disabled="busy" />
            <div class="actions">
                <button v-if="first === 'fresh'" type="button" class="btn primary" :disabled="busy" @click="send('fresh')">Continue on fresh main</button>
                <button type="button" class="btn" :class="{ primary: first === 'rework' }" :disabled="busy || !cause" @click="send('rework', { cause })">Send back to implement</button>
                <button v-if="fresh && first !== 'fresh'" type="button" class="btn" :disabled="busy" @click="send('fresh')">Continue on fresh main</button>
                <button type="button" class="btn" :class="{ primary: first === 'repeat' }" :disabled="busy" @click="send('repeat')">{{ { review: 'Review again', verification: 'Verify again', hooks: 'Run again' }[waiting.need] }}</button>
                <Link v-if="filing" class="btn" :href="filing">{{ mending ? 'File another task' : 'File a task for this breakage' }}</Link>
                <CancelAsk :key="standing" :busy="busy" @cancel="send('cancel', $event)" />
            </div>
        </template>
        <div v-else-if="waiting.need === 'stopped'" class="actions">
            <button type="button" class="btn primary" :disabled="busy" @click="send('repeat')">Run it again</button>
            <CancelAsk :key="standing" :busy="busy" @cancel="send('cancel', $event)" />
        </div>
        <!-- Another stop looks anew; a refresh of the same one keeps what was seen. -->
        <Outcome
            v-else-if="waiting.need === 'unknown'"
            :key="standing"
            :address="address ?? ''"
            :busy="busy"
            :cancelled="!!waiting.cancel"
            :still-runs="waiting.stillRuns"
            @repeat="send('repeat')"
            @cancel="send('cancel', $event)"
        />
        <div v-else-if="['attempts', 'access'].includes(waiting.need)" class="actions">
            <button v-if="!foreign" type="button" class="btn primary" :disabled="busy" @click="send('repeat')">Repeat</button>
            <CancelAsk :key="standing" :busy="busy" @cancel="send('cancel', $event)" />
        </div>
        <!-- A question that cannot be read leaves only the way out. -->
        <div v-else class="actions">
            <CancelAsk :key="standing" :busy="busy" @cancel="send('cancel', $event)" />
        </div>
    </section>
</template>
