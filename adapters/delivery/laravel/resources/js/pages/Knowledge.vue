<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ask, useAction } from '../actions'
import AppLayout from '../components/AppLayout.vue'
import Icon from '../components/Icon.vue'
import KnowledgeDocument from '../components/KnowledgeDocument.vue'
import KnowledgeEdit from '../components/KnowledgeEdit.vue'
import KnowledgeInForce from '../components/KnowledgeInForce.vue'
import NoData from '../components/NoData.vue'
import SentDecisions from '../components/SentDecisions.vue'
import Status from '../components/Status.vue'
import { forgeWords } from '../forge'
import {
    choices, decisions as counted, editable, fell, files, groups, kind, link, means, meansInShort, sends, settle, standing, stands, useDrafts, useMarks,
    type Doc, type Draft, type Fallen, type Held, type Kept, type Read, type SentSet, type Verdict,
} from '../knowledge'
import { remember } from '../remember'
import { frameProps, useLive } from '../socket'
import type { Frame } from '../types'
import '../../css/knowledge.css'
import '../../css/settings.css'

const props = defineProps<Frame & { set?: SentSet | null }>()

const forge = computed(() => forgeWords(props.forge))
const address = computed(() => '/projects/' + props.project.id + '/knowledge')
const connection = useLive({
    project: props.project.id,
    run: () => '',
    // The documents are read from git and the forge, so a live message leaves them alone.
    request: () => ({ only: [...frameProps, 'set'] }),
})

const { all: marks, set: keep } = useMarks(props.project.id)
const { all: drafts, set: keepDrafts } = useDrafts(props.project.id)
const { busy, refusal, post } = useAction()

/** The tab: what waits for a decision, or what is in force. */
const deciding = remember('reel.knowledge.deciding')

/** The reading on the page; null before the first. */
const read = ref<Read | null>(null)
/** Why the last reading brought nothing. */
const failed = ref('')
/** The forge did not answer since the reading on the page. */
const silent = ref(false)
const docs = computed(() => read.value?.docs ?? [])
const grouped = computed(() => groups(docs.value))
const ordered = computed(() => grouped.value.flatMap((g) => g.docs))
const stale = computed(() => !!read.value?.stale || silent.value)

/** Titles seen so far, so that a document that is gone can still be named. */
const titles = new Map<string, string>()
const title = (path: string) => titles.get(path) ?? path.split('/').pop()!

/** The marks the last reading took off, and the documents read anew because of it. */
const fallen = ref<Fallen[]>([])
const changed = ref(new Set<string>())

// The set of the props is there before the next reading.
function heldBy(d: Pick<Doc, 'path' | 'shown' | 'held'>): Held | null {
    const s = props.set
    const mine = s?.underWay ? s.decisions.find((e) => e.path === d.path && e.shown === d.shown) : undefined
    if (!s || !mine) return d.held
    return { set: s.id, verdict: mine.verdict, state: s.state, underWay: true, reason: s.reason, url: s.url, number: s.number, branch: s.branch }
}

/** The window's focus reads again no sooner than this, and an ended set stands this long. */
const freshFor = 30_000
const endedFor = 24 * 60 * 60 * 1000

let asked = 0
let askedAt = 0
async function load() {
    const mine = ++asked
    askedAt = Date.now()
    let got: Read
    try {
        got = await ask<Read>(address.value + '/documents')
    } catch {
        if (mine === asked) failed.value = 'Reel does not answer, so the knowledge could not be read.'
        return
    }
    if (mine !== asked) return
    failed.value = got.error
    if (got.error) return
    // An older reading never takes the place of a newer one.
    silent.value = got.stale && !!read.value && !read.value.stale && !got.noForge
    if (silent.value) return
    for (const d of got.docs) if (opened.has(d.path) && opened.get(d.path) !== d.shown) changed.value.add(d.path)
    read.value = got
    for (const d of [...got.docs, ...got.kept]) titles.set(d.path, d.title)
    // A sending holds what it sends; what is left of the marks is judged by the reading after it.
    if (!got.stale && !busy.value) judge()
    // An edit that is the text of the main branch by now is done with.
    if (!got.stale) for (const d of got.kept) if (drafts.value[d.path]?.text === editable(d)) put(d.path)
    if (!got.docs.some((d) => d.path === current.value)) {
        const first = ordered.value[0]
        // Nothing stood open, so this is where the person begins.
        if (first && !current.value) met.value = first
        current.value = first?.path ?? ''
        reading.value = false
    }
}

function judge() {
    const { kept, fallen: gone } = settle(marks.value, docs.value, heldBy)
    if (!gone.length) return
    keep(kept)
    fallen.value = gone
    for (const f of gone) if (f.why === 'changed') changed.value.add(f.path)
}

watch([() => (props.set ? props.set.id + props.set.state : ''), () => props.autopilot.reach], () => void load())
// Whatever happened while the connection was lost was told to nobody.
let lost = false
watch(connection, (now) => {
    if (now === 'reconnecting' || now === 'restarted') lost = true
    else if (now === 'live' && lost) {
        lost = false
        void load()
    }
})
// A pull request closed or a branch merged by hand writes no event.
const focused = () => {
    if (Date.now() - askedAt >= freshFor) void load()
}
onMounted(() => {
    window.addEventListener('focus', focused)
    void load()
})
onBeforeUnmount(() => window.removeEventListener('focus', focused))

// The open document, and whether a narrow screen shows it in place of the list.
const current = ref('')
const reading = ref(false)
const doc = computed(() => docs.value.find((d) => d.path === current.value))
/** Whichever of the two scrolls: the document beside the list, or on a narrow screen the page. */
const scrolled = () => document.querySelectorAll('.content, .know-doc')
/** What was shown of each document that stood open: another text of it has to be read anew. */
const opened = new Map<string, string>()
watch(doc, (d) => d && opened.set(d.path, d.shown))
/** The document the person went to, with the text it had. A verdict is given on that text alone: a
 *  reading may change it, or put another document in its place, while the person looks elsewhere. */
const met = ref<Pick<Doc, 'path' | 'shown'> | null>(null)
const unmet = computed(() => !!doc.value && (doc.value.path !== met.value?.path || doc.value.shown !== met.value.shown))

async function show(path: string) {
    current.value = path
    met.value = doc.value ?? null
    reading.value = true
    await nextTick()
    for (const at of scrolled()) at.scrollTop = 0
    document.querySelector<HTMLElement>('.know-head h2')?.focus({ preventScroll: true })
}

async function back() {
    reading.value = false
    await nextTick()
    document.querySelector<HTMLElement>('.know-item[aria-current]')?.focus()
}

/** The documents the person asked to decide again, each with the set that is passed over by it. */
const again = ref(new Map<string, string>())
const held = computed(() => (doc.value ? heldBy(doc.value) : null))
const mark = computed(() => (doc.value ? marks.value[doc.value.path] : undefined))
/** An earlier set has it and the person did not ask for it back. */
function isDecided(d: Doc) {
    const by = heldBy(d)
    return !!by && again.value.get(d.path) !== by.set && marks.value[d.path]?.again !== by.set
}
const decided = computed(() => !!doc.value && isDecided(doc.value))
// The button goes with its press, so the focus is handed on.
async function decideAgain(d: Doc, from: Event) {
    // Its own place: of the row and the bar only one is shown.
    const place = (from.currentTarget as HTMLElement).closest('.know-bar') ? '.know-bar .know-offer' : '.know-row .know-act'
    again.value.set(d.path, heldBy(d)!.set)
    await nextTick()
    document.querySelector<HTMLElement>(place)?.focus()
}
// The rules forbid a sending; a set under way only delays it, and says so itself.
const forbidden = computed(() => (read.value && !read.value.stale && !read.value.underWay ? read.value.why : ''))
const offered = computed(() => (doc.value ? choices(doc.value) : []))
const meant = computed(() => (doc.value && !read.value?.stale && !forbidden.value ? means(doc.value, mark.value?.verdict) : ''))

/** Whether the row of a document holds its buttons: that of the one the person is reading. */
const open = (d: Doc) => d.path === current.value && !unmet.value && !read.value!.stale && !forbidden.value && !isDecided(d)
const reopens = (d: Doc) => d.path === current.value && !unmet.value && isDecided(d) && !heldBy(d)!.underWay && !read.value!.stale && !forbidden.value
function choose(d: Doc, to: Verdict) {
    const next = { ...marks.value }
    if (next[d.path]?.verdict === to) delete next[d.path]
    else next[d.path] = { verdict: to, shown: d.shown, again: heldBy(d)?.set ?? '' }
    changed.value.delete(d.path)
    if (refusing.value?.sent.some((s) => s.path === d.path)) refusing.value = null
    fallen.value = fallen.value.filter((f) => f.path !== d.path)
    keep(next)
}

const undecided = computed(() => ordered.value.filter((d) => !heldBy(d) && !marks.value[d.path]))
function nextUndecided() {
    const at = ordered.value.indexOf(doc.value!)
    const later = undecided.value.find((d) => ordered.value.indexOf(d) > at) ?? undecided.value.find((d) => d !== doc.value)
    if (later) void show(later.path)
}

const chosen = computed(() => ordered.value.filter((d) => marks.value[d.path]))
const underWay = computed(() => !!props.set?.underWay || !!read.value?.underWay)
/** Why nothing can be sent now, "" when it can. */
const hindered = computed(() => {
    // A set that waits is one Reel merges: one a person merges is not under way.
    if (underWay.value) return props.set?.state === 'waiting' ? `You can send more once Reel has merged this ${forge.value.request}.` : `You can send more once Reel has sent the last ${props.set?.decisions.some((d) => d.verdict === 'edit') ? 'edit' : 'decisions'}.`
    if (read.value?.noForge) return 'Nothing can be sent now.'
    if (stale.value) return `${forge.value.Service} did not answer.`
    if (failed.value || read.value?.why) return 'Nothing can be sent now.'
    return ''
})
const off = computed(() => !chosen.value.length || busy.value || !!hindered.value)
const yes = computed(() => (read.value ? sends(forge.value)[read.value.level] : ''))
const line = computed(() => (busy.value ? 'Reel is writing the decisions.' : hindered.value || (chosen.value.length ? yes.value : 'Nothing is written until you send.')))

/** The last sending that was refused: the documents the refusal names, as they were sent, or its words. */
const refusing = ref<{ kind: 'changed' | 'held' | 'other'; sent: { path: string; shown: string }[]; words: string } | null>(null)
const refused = computed(() => {
    if (!refusing.value) return null
    const { kind, sent, words } = refusing.value
    if (kind === 'other') return { title: 'Your decisions were not written.', text: words + ' Your choices are kept: send them again.', path: '' }
    const names = sent.map((d) => title(d.path)).join(', ')
    const one = sent.length === 1
    const there = sent.flatMap((s) => docs.value.find((d) => d.path === s.path) ?? [])
    const path = there[0]?.path ?? ''
    if (kind === 'held') return { title: `Nothing was sent: ${names} ${one ? 'is' : 'are'} decided in an earlier set.`, text: 'Choose “Decide again” to pass that set over. Your other choices are kept.', path }
    if (!there.length) return { title: `Nothing was sent: ${names} ${one ? 'waits' : 'wait'} for no decision any more.`, text: `${one ? 'It was' : 'They were'} decided or removed on the main branch. Your other choices are kept.`, path }
    const now = one ? 'This is its text now. Read it again and decide.' : 'Read them again and decide.'
    return { title: `Nothing was sent: ${names} ${one ? 'was' : 'were'} changed by somebody else.`, text: now + ' Your other choices are kept.', path }
})

function send() {
    if (off.value) return
    const sent = chosen.value.map((d) => ({ id: d.id, path: d.path, verdict: marks.value[d.path]!.verdict, shown: marks.value[d.path]!.shown, again: marks.value[d.path]!.again }))
    const from = current.value
    refusing.value = null
    fallen.value = []
    post(address.value + '/decisions', { decisions: sent }, {
        onSuccess: () => {
            const left = { ...marks.value }
            for (const d of sent) delete left[d.path]
            keep(left)
            again.value.clear()
        },
        onError: (errors) => {
            // Said here, and not as one general refusal.
            refusal.value = ''
            const ids = (errors.changed ?? errors.held ?? '').split('\n')
            refusing.value = {
                kind: errors.changed ? 'changed' : errors.held ? 'held' : 'other',
                sent: sent.filter((d) => ids.includes(d.id)),
                words: errors.decisions ?? 'Nothing was done.',
            }
        },
        onFinish: async () => {
            await load()
            // A changed document is opened at the beginning of its new text, unless the person went on reading another.
            const path = refusing.value?.kind === 'changed' && refused.value?.path
            if (path && changed.value.has(path) && current.value === from) void show(path)
        },
    })
}

// The documents in force, and what the person edits of them.
const inForce = computed(() => (read.value?.kept ?? []).map((d) => ({ ...d, held: heldBy(d) })))
const editing = ref('')
/** Why the last edit that was sent was refused. */
const unsent = ref({ path: '', words: '' })
const begun = (d: Kept) => drafts.value[d.path] ?? { shown: d.shown, again: again.value.get(d.path) ?? '' }
/** How the edit of a document stands. A reading that may be old does not say that a text was changed since. */
function stand(d: Kept) {
    const now = stands(begun(d), d)
    return now === 'changed' && stale.value ? 'ready' : now
}
const edited = computed(() => inForce.value.find((d) => d.path === editing.value && ['ready', 'changed'].includes(stand(d)))?.path ?? '')
/** The edits of what is in force no more, or is a link by now: their text is the person's to copy. */
const orphaned = computed(() =>
    !read.value || stale.value ? [] : Object.entries(drafts.value).filter(([path, draft]) => stands(draft, inForce.value.find((d) => d.path === path)) === 'gone').map(([path, { text }]) => ({ path, text })),
)

function put(path: string, draft?: Draft) {
    const next = { ...drafts.value }
    if (draft) next[path] = draft
    else delete next[path]
    keepDrafts(next)
    if (unsent.value.path === path) unsent.value = { path: '', words: '' }
}
const write = (d: Kept, text: string) => put(d.path, text === editable(d) ? undefined : { ...begun(d), text })
function edit(d: Kept, anew: boolean) {
    const draft = drafts.value[d.path]
    if (anew) {
        again.value.set(d.path, d.held!.set)
        if (draft) put(d.path, { ...draft, again: d.held!.set })
    }
    editing.value = d.path
}
function sendEdit(d: Kept) {
    const draft = drafts.value[d.path]
    if (!draft || busy.value || hindered.value || stand(d) !== 'ready') return
    unsent.value = { path: '', words: '' }
    post(address.value + '/decisions', { decisions: [{ id: d.id, path: d.path, verdict: 'edit', shown: draft.shown, again: draft.again, text: draft.text }] }, {
        // The text is kept until the main branch has it: the sending may still fail.
        onSuccess: async () => {
            again.value.delete(d.path)
            // The person may have opened another document meanwhile.
            if (editing.value !== d.path) return
            editing.value = ''
            await nextTick()
            document.querySelector<HTMLElement>('.know-head h2')?.focus({ preventScroll: true })
        },
        onError: (errors) => {
            // Said beside the button, and not as one general refusal.
            refusal.value = ''
            const words = errors.changed
                ? 'The document was changed on the main branch. Compare your text with it, then send again.'
                : errors.held
                  ? 'An earlier edit of it is not merged yet. Wait until it is, or press "Edit again" to send yours beside it.'
                  : (errors.decisions ?? 'Nothing was done. Try again.')
            unsent.value = { path: d.path, words: 'Your edit was not sent. ' + words + ' Your text is kept.' }
        },
        onFinish: () => void load(),
    })
}

// What fell and is not named by the refusal already.
const told = computed(() => fallen.value.filter((f) => !refusing.value?.sent.some((s) => s.path === f.path)))

const shownSet = computed(() => {
    const s = props.set
    if (!s) return null
    const ended = (s.state === 'failed' || s.state === 'merged') && Date.parse(props.now) - Date.parse(s.changedAt) < endedFor
    // An edit left open because the text was changed meanwhile holds nothing, and its reason is still to be read.
    const left = s.reason && s.decisions.some((e) => e.verdict === 'edit' && drafts.value[e.path]?.shown === e.shown && inForce.value.some((d) => d.path === e.path && d.shown !== e.shown))
    return s.underWay || ended || left || read.value?.holding.includes(s.id) ? s : null
})
</script>

<template>
    <AppLayout :frame="$props" :connection="connection" section="knowledge">
        <template #title>
            <h1>Knowledge</h1>
            <div class="seg" role="group" aria-label="Show the knowledge">
                <button type="button" :aria-pressed="!deciding" @click="deciding = false">In force</button>
                <button type="button" :aria-pressed="deciding" @click="deciding = true">To approve <span v-if="docs.length" class="know-count">{{ docs.length }}</span></button>
            </div>
        </template>
        <div class="know" :class="{ reading }">
            <div class="know-top">
                <div v-if="failed" class="banner fails" role="alert">
                    <Icon name="failed" class="tone-fail" /><span class="banner-text">{{ failed }}</span>
                    <button type="button" class="btn small" @click="load">Try again</button>
                </div>
                <div v-if="refused || refusal" class="banner fails" role="alert">
                    <Icon name="failed" class="tone-fail" />
                    <span class="banner-text"><template v-if="refused"><b>{{ refused.title }}</b> {{ refused.text }}</template><template v-else>{{ refusal }}</template></span>
                    <button v-if="refused?.path && refused.path !== current" type="button" class="btn small" @click="show(refused.path)">Open it</button>
                </div>
                <div v-if="stale" class="banner quiet" role="status">
                    <Icon name="pause" />
                    <span v-if="silent" class="banner-text"><b>{{ forge.Service }} did not answer.</b> The page is as it was read before, and your choices are kept.</span>
                    <span v-else-if="read!.noForge" class="banner-text"><b>Reel works with GitHub and GitLab, and does not recognize origin as either.</b> This is the main branch as this Mac has it. Without them, choose the level Commit in <Link :href="'/projects/' + project.id + '/settings'">Settings</Link>: your decisions then stay in your repository. {{ read!.why }}</span>
                    <span v-else class="banner-text"><b>{{ forge.Service }} did not answer.</b> This is the main branch as it was last seen. {{ read!.why }}</span>
                    <button v-if="!read?.noForge" type="button" class="btn small" @click="load">Try again</button>
                </div>
                <p v-if="told.length" class="banner quiet" role="status">
                    <Icon name="pause" />
                    <span class="banner-text"><template v-for="f in told" :key="f.path">Your choice on {{ title(f.path) }} was taken off: {{ fell[f.why] }}. </template></span>
                </p>
                <div v-for="l in orphaned" :key="l.path" class="banner quiet" role="status">
                    <Icon name="pause" />
                    <div class="banner-text">
                        <p><b>{{ title(l.path) }} can no longer be edited here, so your edit of it cannot be sent.</b> Copy what you need of your text.</p>
                        <pre class="artifact-text">{{ l.text }}</pre>
                    </div>
                    <button type="button" class="btn small" @click="put(l.path)">Discard the edit</button>
                </div>
                <SentDecisions v-if="shownSet" :set="shownSet" :now="now" />
            </div>
            <p v-if="!read" class="empty" role="status"><template v-if="!failed">Reading the main branch</template></p>
            <KnowledgeInForce v-else-if="!deciding && read.kept.length" :docs="inForce" :drafts="drafts" :editing="edited" @decide="deciding = true">
                <template #default="{ doc: d }">
                    <KnowledgeEdit
                        :key="d.path" :doc="d" :draft="drafts[d.path]" :open="edited === d.path" :changed="stand(d) === 'changed'"
                        :held="stand(d) === 'held'" :again="!d.held?.underWay && !stale && !forbidden" :forbidden="forbidden" :hindered="forbidden || hindered"
                        :sends="yes" :refused="unsent.path === d.path ? unsent.words : ''" :busy="busy"
                        @open="edit(d, $event)" @write="write(d, $event)" @take="put(d.path, { ...drafts[d.path]!, shown: d.shown })"
                        @close="editing = ''" @discard="put(d.path); editing = ''" @send="sendEdit(d)"
                    />
                </template>
            </KnowledgeInForce>
            <div v-else-if="!deciding" class="empty">
                <h2>No knowledge in force</h2>
                <p>Reel looked at the main branch. A document stands here once you approve it and that is merged.</p>
            </div>
            <div v-else-if="!docs.length" class="empty">
                <h2>Nothing waits for your decision</h2>
                <p>Reel looked at the main branch. A document proposed on a branch shows up here once that branch is merged, and so does a linked file that changed after it was approved.</p>
            </div>
            <template v-else>
                <nav class="know-list" aria-label="Waiting for a decision">
                    <section v-for="g in grouped" :key="g.name">
                        <h2>{{ g.name }} <span class="c3">{{ g.docs.length }}</span></h2>
                        <ul>
                            <li v-for="d in g.docs" :key="d.path" class="know-row" :class="{ current: d.path === current }">
                                <button type="button" class="know-item" :aria-current="d.path === current ? 'true' : undefined" @click="show(d.path)">
                                    <b>{{ d.title }}</b>
                                    <span class="c2"><template v-if="d.type">{{ kind(d) }}</template><NoData v-else why="The document names no type" />{{ d.link ? ', links ' + d.source : ', binds ' + files(d.total) }}</span>
                                </button>
                                <!-- Beside the document the list says no "undecided"; the open row has its buttons instead. -->
                                <Status :class="{ unsaid: open(d) || (!marks[d.path] && !heldBy(d) && !changed.has(d.path)) }" :said="standing(d, heldBy(d), marks[d.path], changed.has(d.path))" />
                                <div v-if="open(d)" class="know-acts" role="group" :aria-label="'Your decision on ' + d.title">
                                    <button v-for="c in choices(d)" :key="c.to" type="button" class="know-act" :aria-pressed="marks[d.path]?.verdict === c.to" :title="c.means" :disabled="busy" @click="choose(d, c.to)">{{ c.short ?? c.label }}</button>
                                </div>
                                <div v-else-if="reopens(d)" class="know-acts">
                                    <button type="button" class="know-act" @click="decideAgain(d, $event)">Decide again</button>
                                </div>
                            </li>
                        </ul>
                    </section>
                </nav>
                <KnowledgeDocument v-if="doc" :key="doc.path" :doc="doc" :decided="decided" :means="meant" :chosen="!!mark" :renewed="changed.has(doc.path) && refused?.path !== doc.path" @back="back" />
            </template>
        </div>
        <template v-if="deciding && docs.length && doc" #dock>
            <div class="know-bar" :class="{ list: !reading }">
                <div v-if="unmet && !read!.stale" class="know-choose">
                    <p class="c2">{{ met?.path === doc.path ? 'The text was changed while it stood open.' : 'What you had open waits for no decision any more. This is another document.' }}</p>
                    <button type="button" class="btn" @click="show(doc.path)">{{ met?.path === doc.path ? 'Read it again' : 'Read it' }}</button>
                </div>
                <div v-else-if="decided" class="know-choose">
                    <p v-if="held!.underWay" class="c2">You decided this one. It is in force once the {{ forge.request }} is merged.</p>
                    <template v-else>
                        <p class="c2">
                            An earlier set decided this one, and it is not merged. {{ held!.reason }}
                            <a v-if="link(held!.url)" :href="link(held!.url)" target="_blank" rel="noreferrer">{{ forge.Request }} {{ forge.sigil }}{{ held!.number }}</a>
                            <code v-else>{{ held!.branch }}</code>
                        </p>
                        <button v-if="!read!.stale && !forbidden" type="button" class="btn know-offer" @click="decideAgain(doc, $event)">Decide again</button>
                    </template>
                </div>
                <div v-else-if="forbidden" class="know-choose"><p class="c2">{{ forbidden }}</p></div>
                <div v-else-if="!read!.stale" class="know-choose" role="group" :aria-label="'Your decision on ' + doc.title">
                    <p v-if="meant" id="know-means" class="c2 know-means" :class="{ chosen: !!mark }" :title="meant">{{ meansInShort(doc, mark?.verdict) }}</p>
                    <button
                        v-for="c in offered" :key="c.to" type="button" class="btn know-offer" :aria-pressed="mark?.verdict === c.to"
                        :aria-describedby="meant ? 'know-means' : undefined" :disabled="busy" @click="choose(doc, c.to)"
                    >{{ c.label }}</button>
                    <button v-if="undecided.some((d) => d !== doc)" type="button" class="btn ghost" @click="nextUndecided">Next undecided</button>
                </div>
                <div class="know-send">
                    <p class="c2">{{ line }}</p>
                    <button type="button" class="btn primary" :disabled="off" @click="send">
                        {{ busy ? 'Sending' : chosen.length ? 'Send ' + counted(chosen.length) : 'Send decisions' }}
                    </button>
                </div>
            </div>
        </template>
    </AppLayout>
</template>
