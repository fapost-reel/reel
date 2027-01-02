<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ask, useAction } from '../actions'
import AppLayout from '../components/AppLayout.vue'
import Icon from '../components/Icon.vue'
import Proposals from '../components/Proposals.vue'
import RoadmapItem from '../components/RoadmapItem.vue'
import SentRoadmap from '../components/SentRoadmap.vue'
import SentSpec from '../components/SentSpec.vue'
import Status from '../components/Status.vue'
import { forgeWords } from '../forge'
import { frameProps, useLive } from '../socket'
import {
    after, changes, counts, fell, markOf, nextUp, offered, opens, phaseName, settle, summary, useMarks, waits,
    type Fell, type Item, type Mark, type Marks, type Phase, type Read, type SentSet, type Spec,
} from '../specs'
import type { Frame, Proposal } from '../types'
import '../../css/knowledge.css'
import '../../css/settings.css'
import '../../css/specs.css'

const props = defineProps<Frame & { set?: SentSet | null; specSets?: Record<string, SentSet>; proposals?: Proposal[] }>()

const forge = computed(() => forgeWords(props.forge))
const address = computed(() => '/projects/' + props.project.id + '/specs')
const connection = useLive({ project: props.project.id, run: () => '', request: () => ({ only: [...frameProps, 'set', 'specSets', 'proposals'] }) })
const { marks, set: keep } = useMarks(props.project.id)
const { busy, refusal, post } = useAction()

/** The reading on the page; null before the first. */
const read = ref<Read | null>(null)
/** Why the last reading brought nothing. */
const failed = ref('')
/** The forge did not answer since the reading on the page. */
const silent = ref(false)

/** The window's focus asks git and the forge again no sooner than this; before it, the tasks' files alone. */
const freshFor = 30_000
/** An ended set stands on the page this long. */
const endedFor = 24 * 60 * 60 * 1000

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
        got = await ask<Read>(address.value + '/documents' + (live ? '?live=1' : ''))
    } catch {
        if (mine === asked) failed.value = 'Reel does not answer, so the specifications could not be read.'
        return
    } finally {
        if (!live) full--
    }
    if (mine !== asked) return
    // What a full reading could not do stands until the next one.
    if (!live || got.error) failed.value = got.error
    if (got.error) return
    if (!live) {
        silent.value = got.stale && !!read.value && !read.value.stale && !got.noForge
        if (silent.value) {
            // An older branch never takes the place of a newer one; over the same one the tasks are news.
            if (got.commit === read.value!.commit) read.value = { ...got, stale: false }
            return
        }
    }
    read.value = got
    // A sending holds what it sends; what is left of the marks is judged by the reading after it.
    if (!live && !got.stale && !busy.value) judge()
}

/** The marks the last reading took off. */
const fallen = ref<{ heading: string; why: Fell }[]>([])
function judge() {
    const gone: typeof fallen.value = []
    for (const [id, of] of Object.entries(marks.value)) {
        const judged = settle(of, specs.value.find((s) => s.id === id))
        if (!judged.fallen.length) continue
        keep(id, judged.kept)
        gone.push(...judged.fallen)
    }
    if (gone.length) fallen.value = gone
}

const specSetsNow = () => Object.values(props.specSets ?? {}).map((s) => s.id + s.state).join()
watch([() => (props.set ? props.set.id + props.set.state : ''), specSetsNow, () => props.autopilot.reach], () => void load())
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

// The set of the props is there before the next reading, so its items are held at once.
const specs = computed(() => {
    const all = read.value?.specs ?? []
    const s = props.set
    if (!s?.underWay) return all
    const held = (spec: Spec, i: Item): Item => {
        const e = s.edits.find((e) => e.spec === spec.id && e.handle === i.handle)
        return e ? { ...i, held: { action: e.action, task: e.task, url: s.url, number: s.number, branch: s.branch, underWay: true } } : i
    }
    return all.map((spec) => ({ ...spec, phases: spec.phases.map((p) => ({ ...p, items: p.items.map((i) => held(spec, i)) })) }))
})
// The open specification, and whether a narrow screen shows it in place of the list.
const current = ref('')
const reading = ref(false)
const spec = computed(() => specs.value.find((s) => s.id === current.value) ?? specs.value.find((s) => !s.broken) ?? specs.value[0])
const tab = ref<'roadmap' | 'text'>('roadmap')

async function show(id: string) {
    current.value = id
    reading.value = true
    tab.value = 'roadmap'
    await nextTick()
    document.querySelector<HTMLElement>('.spec-body h2')?.focus({ preventScroll: true })
}

/** What the person opened or shut, by specification and section. */
const chosen = ref(new Map<string, boolean>())
const shown = ref(new Set<string>())
const key = (at: number) => spec.value!.id + ':' + at
const open = (p: Phase, at: number) => chosen.value.get(key(at)) ?? opens(spec.value!, p)
/** Done items are folded away only while others stand beside them. */
const folded = (p: Phase, at: number) => (shown.value.has(key(at)) || p.items.every((i) => i.checked) ? 0 : p.items.filter((i) => i.checked).length)

const sum = computed(() => counts(spec.value!))
const up = computed(() => nextUp(spec.value!))
async function goUp() {
    chosen.value.set(key(up.value.at), true)
    await nextTick()
    document.querySelectorAll<HTMLElement>('.phase-head')[up.value.at]?.scrollIntoView({ block: 'start' })
}

const underWay = computed(() => !!props.set?.underWay)
const stale = computed(() => !!read.value?.stale || silent.value)
const editable = computed(() => !stale.value && !underWay.value && !read.value?.unsendable && !spec.value?.blocked)

const chosenMarks = computed<Marks>(() => marks.value[spec.value?.id ?? ''] ?? {})
const marked = computed(() => Object.values(chosenMarks.value))
/** The item whose form is open, by specification and handle. */
const form = ref('')
const formKey = (i: Item) => spec.value!.id + ':' + i.handle
function choose(i: Item, mark: Mark | null) {
    const next = { ...chosenMarks.value }
    if (mark) next[i.handle] = mark
    else delete next[i.handle]
    fallen.value = []
    refused.value = null
    keep(spec.value!.id, next)
    form.value = ''
}
function press(phase: number, i: Item) {
    const mark = chosenMarks.value[i.handle]
    if (mark?.action === 'check') choose(i, null)
    else if (!mark && offered(i) === 'check') choose(i, markOf('check', phase, i))
    else form.value = form.value === formKey(i) ? '' : formKey(i)
}
/** The unnamed tasks no other choice names already. */
const unnamedFor = (i: Item) => spec.value!.unnamed.filter((u) => !marked.value.some((m) => m.handle !== i.handle && (m.linked === u || m.id === u)))

const blocked = computed(() => spec.value?.blocked || read.value?.unsendable || '')
const off = computed(() => !marked.value.length || busy.value || !editable.value || !!failed.value)
const line = computed(() => {
    if (busy.value) return 'Reel is filing the tasks and writing the roadmap.'
    if (underWay.value) return 'The last changes are still under way.'
    if (read.value?.noForge) return 'Nothing can be sent now.'
    if (stale.value) return `${forge.value.Service} did not answer, so nothing can be sent now.`
    if (failed.value || blocked.value) return 'Nothing can be sent now.'
    return marked.value.length ? summary(marked.value, read.value!.level, forge.value) : 'Nothing is written until you send.'
})

/** The last sending that was refused. */
const refused = ref<{ title: string; text: string } | null>(null)
function send() {
    if (off.value) return
    const id = spec.value!.id
    const sent = marked.value
    const items = sent.map((m) => {
        const item = spec.value!.phases.flatMap((p) => p.items).find((i) => i.handle === m.handle)!
        return {
            handle: m.handle, text: m.text, phase: m.phase, checked: m.checked, task: m.task, action: m.action,
            title: m.title, id: m.id, goal: m.goal, priority: m.priority,
            after: m.action === 'check' ? [] : after(waits(spec.value!, item, chosenMarks.value)), linked: m.linked,
        }
    })
    refused.value = null
    fallen.value = []
    const drop = (gone: Mark[]) => keep(id, Object.fromEntries(Object.entries(marks.value[id] ?? {}).filter(([h]) => !gone.some((m) => m.handle === h))))
    post(address.value + '/send', { spec: id, items }, {
        onSuccess: () => drop(sent),
        onError: (errors) => {
            // Said here, and not as one general refusal.
            refusal.value = ''
            const names = (lines: string) => sent.filter((m) => lines.split('\n').includes(m.handle)).map((m) => `“${m.heading}”`).join(', ') || 'an item'
            const many = (lines: string) => lines.split('\n').length > 1
            if (errors.filed) {
                // Those tasks are there now: filing them again would only say that their ids are taken.
                drop(sent.filter((m) => m.action === 'file'))
                refused.value = { title: 'The tasks are filed, the roadmap was not sent.', text: errors.filed + ' Link each to its item with “One that is there” and send again.' }
            } else if (errors.saved) {
                // Which of them were made the next reading says: theirs are the ids no item names.
                refused.value = { title: 'Tasks were made, the roadmap was not sent.', text: errors.saved + ' Link each of them to its item with “One that is there” and send again.' }
            } else if (errors.changed) {
                refused.value = { title: `Nothing was sent: ${names(errors.changed)} changed since you read ${many(errors.changed) ? 'them' : 'it'}.`, text: 'Your other choices are kept.' }
            } else if (errors.held) {
                refused.value = { title: `Nothing was sent: ${names(errors.held)} ${many(errors.held) ? 'were' : 'was'} changed in an earlier set that is not done with.`, text: 'Your other choices are kept.' }
            } else {
                refused.value = { title: 'The changes were not sent.', text: (errors.roadmap ?? 'No reason was given.') + ' Your choices are kept.' }
            }
        },
        onFinish: () => void load(),
    })
}

const shownSet = computed(() => {
    const s = props.set
    if (!s) return null
    const ended = (s.state === 'failed' || s.state === 'merged') && Date.parse(props.now) - Date.parse(s.changedAt) < endedFor
    return s.underWay || ended || read.value?.holding.includes(s.id) ? s : null
})

/** The last edit of the open specification's text, while it is not done with or ended lately. */
const shownEdit = computed(() => {
    const s = spec.value && props.specSets?.[spec.value.id]
    if (!s) return null
    const ended = (s.state === 'failed' || s.state === 'merged') && Date.parse(props.now) - Date.parse(s.changedAt) >= endedFor
    return ended ? null : s
})

const short = (s: Spec) => s.title.split(' — ').slice(1).join(' — ') || s.title
const unreadable = (label: string) => ({ icon: 'failed', label, tone: 'fail' }) as const
</script>

<template>
    <AppLayout :frame="$props" :connection="connection" section="specs">
        <template #title><h1>Specs</h1></template>
        <div class="know specs" :class="{ reading }">
            <div class="know-top">
                <div v-if="failed" class="banner fails" role="alert">
                    <Icon name="failed" class="tone-fail" /><span class="banner-text">{{ failed }}</span>
                    <button type="button" class="btn small" @click="load()">Try again</button>
                </div>
                <div v-if="refused || refusal" class="banner fails" role="alert">
                    <Icon name="failed" class="tone-fail" />
                    <span class="banner-text"><template v-if="refused"><b>{{ refused.title }}</b> {{ refused.text }}</template><template v-else>{{ refusal }}</template></span>
                </div>
                <p v-if="fallen.length" class="banner quiet" role="status">
                    <Icon name="pause" />
                    <span class="banner-text"><template v-for="f in fallen" :key="f.heading + f.why">Your choice on “{{ f.heading }}” was taken off: {{ fell[f.why] }}. </template></span>
                </p>
                <div v-if="silent || read?.stale" class="banner quiet" role="status">
                    <Icon name="pause" />
                    <span v-if="silent" class="banner-text"><b>{{ forge.Service }} did not answer.</b> The page is as it was read before.</span>
                    <span v-else-if="read!.noForge" class="banner-text"><b>Reel works with GitHub and GitLab, and does not recognize origin as either.</b> This is the main branch as this Mac has it. Without them, choose the level Commit in <Link :href="'/projects/' + project.id + '/settings'">Settings</Link>: your roadmap edits then stay in your repository. {{ read!.why }}</span>
                    <span v-else class="banner-text"><b>{{ forge.Service }} did not answer.</b> This is the main branch as it was last seen. {{ read!.why }}</span>
                    <button v-if="!read?.noForge" type="button" class="btn small" @click="load()">Try again</button>
                </div>
                <Proposals :project="project.id" :proposals="proposals ?? []" />
                <SentRoadmap v-if="shownSet" :set="shownSet" :now="now" />
            </div>
            <p v-if="!read" class="empty" role="status"><template v-if="!failed">Reading the main branch</template></p>
            <div v-else-if="!spec" class="empty">
                <h2>No specifications yet</h2>
                <p>They are written with the <code>jig-idea</code> skill under <code>.ai/specs/</code>. One merged into the main branch shows here.</p>
            </div>
            <template v-else>
                <nav class="know-list" aria-label="Specifications">
                    <section>
                        <h2>Specifications <span class="c3">{{ specs.length }}</span></h2>
                        <ul>
                            <li v-for="s in specs" :key="s.id" class="know-row" :class="{ current: s.id === spec.id }">
                                <button type="button" class="know-item" :aria-current="s.id === spec.id ? 'true' : undefined" @click="show(s.id)">
                                    <span class="spec-name">
                                        <b>{{ s.id }}</b>
                                        <Status v-if="s.broken" :said="unreadable('Cannot be read')" />
                                        <span v-else-if="s.epic" class="c3">on its epic</span>
                                        <span v-else class="c3">{{ counts(s).done }} of {{ counts(s).total }}</span>
                                    </span>
                                    <span class="c2">{{ s.broken || short(s) }}</span>
                                    <span v-if="!s.broken && !s.epic" class="meter" aria-hidden="true">
                                        <i :style="{ flexGrow: counts(s).done }" /><i class="filed" :style="{ flexGrow: counts(s).filed }" /><i class="none" :style="{ flexGrow: counts(s).total - counts(s).done - counts(s).filed }" />
                                    </span>
                                </button>
                            </li>
                        </ul>
                    </section>
                </nav>
                <div class="spec-body">
                    <div v-if="spec.broken" class="empty">
                        <button type="button" class="btn small know-back" @click="reading = false">Back to the list</button>
                        <h2 tabindex="-1">{{ spec.id }} cannot be shown</h2>
                        <p>{{ spec.broken }} Fix it on the main branch: the other specifications are not affected.</p>
                        <button v-if="spec.hasText && tab !== 'text'" type="button" class="btn" @click="tab = 'text'">Read spec.md</button>
                    </div>
                    <div v-else class="spec-head">
                        <button type="button" class="btn small know-back" @click="reading = false">Back to the list</button>
                        <h2 tabindex="-1">{{ spec.title }}</h2>
                        <p v-if="spec.summary" class="c2">{{ spec.summary }}</p>
                        <template v-if="!spec.epic">
                            <span class="meter" aria-hidden="true"><i :style="{ flexGrow: sum.done }" /><i class="filed" :style="{ flexGrow: sum.filed }" /><i class="none" :style="{ flexGrow: sum.total - sum.done - sum.filed }" /></span>
                            <p class="spec-line">
                                <span><b>{{ sum.done }} of {{ sum.total }}</b> done</span><span>{{ sum.filed }} filed</span><span>{{ sum.notFiled }} not filed</span><span>{{ sum.fog }} fog</span>
                                <span v-if="sum.behind" class="c2">{{ sum.behind }} merged, not checked</span>
                            </p>
                        </template>
                        <div class="spec-line">
                            <div class="seg">
                                <button type="button" :aria-pressed="tab === 'roadmap'" @click="tab = 'roadmap'">Roadmap</button>
                                <button type="button" :aria-pressed="tab === 'text'" @click="tab = 'text'">Specification</button>
                            </div>
                            <span class="c3">As the main branch has it, commit {{ read.commit.slice(0, 7) }}</span>
                        </div>
                    </div>
                    <SentSpec v-if="shownEdit" :set="shownEdit" />
                    <pre v-if="tab === 'text'" class="spec-text">{{ spec.text }}</pre>
                    <p v-else-if="spec.broken" />
                    <p v-else-if="spec.epic" class="banner quiet"><Icon name="pause" /><span class="banner-text"><b>Progress is on the epic.</b> This roadmap is built on a branch of its own, so nothing is counted here.</span></p>
                    <template v-else>
                        <p v-if="blocked" class="banner quiet"><Icon name="pause" /><span class="banner-text">{{ blocked }}</span></p>
                        <p v-if="!spec.hasWaves" class="banner quiet"><Icon name="pause" /><span class="banner-text">This roadmap has no waves.</span></p>
                        <p v-if="spec.problems.length" class="banner quiet">
                            <Icon name="pause" />
                            <span class="banner-text">
                                <template v-for="p in spec.problems" :key="p.wave + p.why + p.entry">Wave {{ p.wave }} entry “{{ p.entry }}” {{ p.why === 'unmatched' ? 'names no item' : p.why === 'ambiguous' ? 'names more than one item' : 'names an item another entry names too' }}. </template>
                                Its wave holds those after it.
                            </span>
                        </p>
                        <div v-if="up.titles.length" class="banner quiet">
                            <Icon name="ready" />
                            <span class="banner-text"><b>Next in the plan:</b> {{ up.titles.join(', ') }}. {{ up.titles.length > 1 ? 'Their waves are' : 'Its wave is' }} open.</span>
                            <button type="button" class="btn small" @click="goUp">{{ up.phase >= 0 ? 'Go to phase ' + up.phase : 'Show it' }}</button>
                        </div>
                        <section v-for="(p, at) in spec.phases" :key="at">
                            <button type="button" class="phase-head" :class="{ shut: !open(p, at) }" :aria-expanded="open(p, at)" @click="chosen.set(key(at), !open(p, at))">
                                <Icon name="chevron" />{{ phaseName(p) }}<span class="n c3">{{ p.done }} of {{ p.total }} done</span>
                            </button>
                            <template v-if="open(p, at)">
                                <ul>
                                    <template v-for="i in p.items" :key="i.handle">
                                        <RoadmapItem
                                            v-if="!i.checked || !folded(p, at)" :key="spec.id + ':' + i.handle" :spec="spec" :phase="p.phase" :item="i" :editable="editable"
                                            :mark="chosenMarks[i.handle]" :open="form === formKey(i)"
                                            :waits="form === formKey(i) ? waits(spec, i, chosenMarks) : []" :unnamed="unnamedFor(i)"
                                            @press="press(p.phase, i)" @add="choose(i, $event)" @leave="choose(i, null)"
                                        />
                                    </template>
                                </ul>
                                <p v-if="folded(p, at)" class="more"><button type="button" class="btn small ghost" @click="shown.add(key(at))">Show {{ folded(p, at) }} done {{ folded(p, at) === 1 ? 'item' : 'items' }}</button></p>
                            </template>
                        </section>
                    </template>
                </div>
            </template>
        </div>
        <template v-if="read && spec && !spec.broken && !spec.epic && tab === 'roadmap'" #dock>
            <div class="road-bar">
                <p class="c2">{{ line }}</p>
                <button type="button" class="btn primary" :disabled="off" @click="send">
                    {{ busy ? 'Sending' : marked.length ? 'Send ' + changes(marked.length) : 'Send changes' }}
                </button>
            </div>
        </template>
    </AppLayout>
</template>
