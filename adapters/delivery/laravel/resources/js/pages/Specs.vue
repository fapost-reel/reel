<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ask } from '../actions'
import AppLayout from '../components/AppLayout.vue'
import Icon from '../components/Icon.vue'
import RoadmapItem from '../components/RoadmapItem.vue'
import Status from '../components/Status.vue'
import { forgeWords } from '../forge'
import { frameProps, useLive } from '../socket'
import { counts, nextUp, opens, phaseName, type Phase, type Read, type Spec } from '../specs'
import type { Frame } from '../types'
import '../../css/knowledge.css'
import '../../css/specs.css'

const props = defineProps<Frame>()

const forge = computed(() => forgeWords(props.forge))
const address = computed(() => '/projects/' + props.project.id + '/specs')
const connection = useLive({ project: props.project.id, run: () => '', request: () => ({ only: [...frameProps] }) })

/** The reading on the page; null before the first. */
const read = ref<Read | null>(null)
/** Why the last reading brought nothing. */
const failed = ref('')
/** The forge did not answer since the reading on the page. */
const silent = ref(false)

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
        silent.value = got.stale && !!read.value && !read.value.stale
        if (silent.value) {
            // An older branch never takes the place of a newer one; over the same one the tasks are news.
            if (got.commit === read.value!.commit) read.value = { ...got, stale: false }
            return
        }
    }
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

const specs = computed(() => read.value?.specs ?? [])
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
                <div v-if="silent || read?.stale" class="banner quiet" role="status">
                    <Icon name="pause" />
                    <span v-if="silent" class="banner-text"><b>{{ forge.Service }} did not answer.</b> The page is as it was read before.</span>
                    <span v-else class="banner-text"><b>{{ forge.Service }} did not answer.</b> This is the main branch as it was last seen. {{ read!.why }}</span>
                    <button type="button" class="btn small" @click="load()">Try again</button>
                </div>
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
                            <li v-for="s in specs" :key="s.id">
                                <button type="button" class="know-item" :aria-current="s.id === spec.id ? 'true' : undefined" @click="show(s.id)">
                                    <b>{{ s.id }}</b>
                                    <Status v-if="s.broken" :said="unreadable('Cannot be read')" />
                                    <span v-else-if="s.epic" class="c3">on its epic</span>
                                    <span v-else class="c3">{{ counts(s).done }} of {{ counts(s).total }}</span>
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
                    <pre v-if="tab === 'text'" class="spec-text">{{ spec.text }}</pre>
                    <p v-else-if="spec.broken" />
                    <p v-else-if="spec.epic" class="banner quiet"><Icon name="pause" /><span class="banner-text"><b>Progress is on the epic.</b> This roadmap is built on a branch of its own, so nothing is counted here.</span></p>
                    <template v-else>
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
                                        <RoadmapItem v-if="!i.checked || !folded(p, at)" :spec="spec" :item="i" />
                                    </template>
                                </ul>
                                <p v-if="folded(p, at)" class="more"><button type="button" class="btn small ghost" @click="shown.add(key(at))">Show {{ folded(p, at) }} done {{ folded(p, at) === 1 ? 'item' : 'items' }}</button></p>
                            </template>
                        </section>
                    </template>
                </div>
            </template>
        </div>
    </AppLayout>
</template>
