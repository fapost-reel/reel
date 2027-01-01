<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useAction } from '../actions'
import AppLayout from '../components/AppLayout.vue'
import ChooseAccount from '../components/ChooseAccount.vue'
import HeldLine from '../components/HeldLine.vue'
import HeldSaid from '../components/HeldSaid.vue'
import Icon from '../components/Icon.vue'
import Proposals from '../components/Proposals.vue'
import QueueBoard from '../components/QueueBoard.vue'
import QueueRow from '../components/QueueRow.vue'
import QueueWaits from '../components/QueueWaits.vue'
import Window from '../components/Window.vue'
import { choices, dropInto, dropOn, name, nothingNext, passes, placed, queued, resumable, runnable, sections, step, target as named, underWay, type Move, type Section } from '../queue'
import { remember } from '../remember'
import { choose, frameProps, reload, useLive } from '../socket'
import { useStart } from '../start'
import { useHeldStarts } from '../starts'
import { useSwitching } from '../switching'
import type { Frame, Proposal, Queue, QueueItem, QueueWait } from '../types'

const props = defineProps<Frame & { queue: Queue; proposals?: Proposal[] }>()

const connection = useLive({
    project: props.project.id,
    run: () => '',
    request: () => ({ only: [...frameProps, 'queue', 'proposals'] }),
})
// Jig changes the queue's file too, and writes no event of it.
const reread = () => void reload(['queue'])
onMounted(() => window.addEventListener('focus', reread))
onBeforeUnmount(() => window.removeEventListener('focus', reread))

/** The queue as columns, rather than a list by priority. */
const board = remember('reel.queue.board', true)

const at = computed(() => '/projects/' + props.project.id)
const items = computed(() => props.queue.items)
const all = computed(() => sections(items.value))
const under = computed(() => [...underWay(items.value), ...(props.queue.beside ?? [])])
/** There is something to show, in the queue or beside it. */
const any = computed(() => items.value.length + (props.queue.beside?.length ?? 0) > 0)
const finished = computed(() => items.value.filter((i) => i.finished).map((i) => i.id))
const unreadable = computed(() => items.value.find((i) => i.hold === 'unreadable')?.id)
const find = (id: string) => items.value.find((i) => i.id === id)

const { busy, refusal, post } = useAction()
const spoken = ref('')

/** One change at a time; after runs once the new queue is on the page. */
function send(path: 'change' | 'prune', data: Record<string, unknown>, after: () => void) {
    ask('/queue/' + path, { ...data, revision: props.queue.revision }, after)
}
function ask(path: string, data: object, after: () => void) {
    if (busy.value) return
    spoken.value = ''
    // An answer asked for before the change would put the old order back.
    choose((done) => post(at.value + path, data as never, { onSuccess: () => void nextTick(after), onFinish: done }))
}

// Over the edge of a group the row is drawn anew, so the button is looked up again; the old row
// stays on the page for a moment, leaving.
const focus = (label: string) =>
    document.querySelector<HTMLButtonElement>(`li:not(.queue-leave-active) button[aria-label="${label}"]`)?.focus()
/** To what is open of a task: its window on the board, its button in the list. */
const focusOpen = (id: string) => (board.value ? document.querySelector<HTMLElement>('[role="dialog"]')?.focus() : focus(`What ${id} waits for`))

function place(item: QueueItem, move: Move, button = '') {
    const { id, priority } = item
    send('change', { op: 'move', task: id, ...move }, () => {
        spoken.value = placed(items.value, id, priority)
        if (button) focus(button)
    })
}

function move(item: QueueItem, by: -1 | 1) {
    const to = step(all.value, item, by)
    if (to) place(item, to, `Move ${item.id} ${by < 0 ? 'up' : 'down'}`)
    else spoken.value = `${item.id} is already ${by < 0 ? 'first' : 'last'}.`
}

/** Asks for a pause or takes it back: of the run where Reel has one, else in Jig's queue. */
function pause(item: QueueItem) {
    const { id, run } = item
    const back = resumable(item)
    const after = () => {
        spoken.value = !back ? `${id} is paused.` : item.started ? `${id} goes on.` : `${id} is in the queue again.`
        focus(`${back ? 'Pause' : 'Resume'} ${id}`)
    }
    if (run) ask('/runs/' + run + (back ? '/resume' : '/pause'), (back && item.paused) || {}, after)
    else send('change', { op: back ? 'cancel' : 'request', task: id }, after)
}

// What holds a start by hand, at the tasks and once above them: the same reason often holds them all.
const holds = useHeldStarts(() => props.project.id, () => items.value.filter(runnable).map((i) => i.id), () => props.runs)
/** The reason that holds the most tasks, and how many others there are. */
const heldMost = computed(() => {
    const all = Object.values(holds.held.value)
    const times = (why: string) => all.filter((h) => h.why === why).length
    const most = [...all].sort((a, b) => times(b.why) - times(a.why))[0]
    return most && { held: most, more: new Set(all.map((h) => h.why)).size - 1 }
})

// A task brought to In progress is run as by "Run a task", and the person stays on the board.
const starts = useStart((path) => at.value + path, { stay: true, refused: () => void holds.again(), started: () => (spoken.value = `${starts.starting.value} runs.`) })
const { starting, logins } = starts
/** The task whose start would pass something over, while the person is asked. */
const asked = ref<QueueItem>()
const { switching } = useSwitching()
function start(item: QueueItem, sure = false) {
    asked.value = undefined
    refusal.value = starts.refusal.value = ''
    if (busy.value || starts.busy.value) return
    if (switching.value?.phase === 'waiting') return void (refusal.value = 'Nothing was started: Reel waits to switch to another build.')
    if (!sure && passes(item, props.queue)) return void (asked.value = item)
    const run = () => starts.start(item.id)
    // The pause first: a refused start leaves the task in the backlog, where its reason can be mended.
    if (item.pauseAsked) send('change', { op: 'cancel', task: item.id }, () => setTimeout(run))
    else run()
}

// What a task waits for is open for one task at a time. Kept by id: a reload draws the rows anew.
const linking = ref('')
const on = ref('')
const reason = ref('')
const lacks = ref('')
const opened = computed(() => queued(items.value).find((i) => i.id === linking.value))
// What was open in one view is not in the other.
watch(board, () => (linking.value = ''))
function toggle(id: string) {
    linking.value = linking.value === id ? '' : id
    on.value = reason.value = lacks.value = ''
}

function depend({ id }: QueueItem) {
    const other = on.value
    lacks.value = !other ? 'Choose the task it waits for.' : !reason.value.trim() ? 'Say why it waits. The next person reads it here.' : ''
    if (lacks.value) return
    send('change', { op: 'depend', task: id, on: other, reason: reason.value.trim() }, () => {
        spoken.value = `${id} waits for ${other} now.`
        on.value = reason.value = ''
        focusOpen(id)
    })
}

function undepend({ id }: QueueItem, wait: QueueWait) {
    send('change', { op: 'undepend', task: id, on: wait.on }, () => {
        spoken.value = `${id} no longer waits for ${named(wait.on)}.`
        focusOpen(id)
    })
}

const prune = () => send('prune', {}, () => (spoken.value = 'The finished tasks are out of the queue.'))

// A dragged task is held by its id, and so is the row it is over.
const dragged = ref('')
const over = ref({ id: '', below: false })
const into = ref('')
const held = computed(() => find(dragged.value))
function nowhere() {
    into.value = ''
    over.value = { id: '', below: false }
}
function release() {
    dragged.value = ''
    nowhere()
}
const priorityOf = (move: Move | undefined) => (move?.priority === undefined ? '' : move.priority < 0 ? '-' : String(move.priority))
const turned = (move: Move | undefined) => (held.value && priorityOf(move) ? name(held.value.priority) + ' → ' + name(priorityOf(move)) : '')

function hover(item: QueueItem, event: DragEvent) {
    into.value = ''
    const box = (event.currentTarget as HTMLElement).getBoundingClientRect()
    const below = event.clientY > box.top + box.height / 2
    const allowed = held.value && dropOn(held.value, item, below)
    over.value = allowed ? { id: item.id, below } : { id: '', below: false }
    if (allowed) event.preventDefault()
}

function hoverHead(section: Section, event: DragEvent) {
    over.value = { id: '', below: false }
    const allowed = held.value && dropInto(held.value, section)
    into.value = allowed ? section.key : ''
    if (allowed) event.preventDefault()
}

function drop(to: (item: QueueItem) => Move | undefined) {
    const item = held.value
    const move = item && to(item)
    release()
    if (item && move) place(item, move)
}

const mark = (id: string) => (over.value.id !== id ? '' : over.value.below ? 'below' : 'above')
const turn = (item: QueueItem) => (over.value.id === item.id && held.value ? turned(dropOn(held.value, item, over.value.below)) : '')
</script>

<template>
    <AppLayout :frame="$props" :connection="connection" section="queue">
        <template #title>
            <h1>Queue</h1>
            <div v-if="any" class="seg" role="group" aria-label="Show the queue as">
                <button type="button" :aria-pressed="board" @click="board = true">Board</button>
                <button type="button" :aria-pressed="!board" @click="board = false">List</button>
            </div>
        </template>
        <!-- The room between two groups is no place to drop on, so no row beside it says that it is. -->
        <div class="queue" :class="{ 'as-board': board && any }" @dragover.self="nowhere">
            <Proposals :project="project.id" :proposals="proposals ?? []" />
            <p v-if="queue.error" class="banner fails" role="alert">
                <Icon name="failed" class="tone-fail" /><span class="banner-text">{{ queue.error }}</span>
            </p>
            <p v-if="queue.alone.length" class="banner quiet">
                <Icon name="pause" /><span class="banner-text"><b>{{ queue.alone.join(', ') }} is a hotfix and runs alone.</b> Nothing else starts until it ends.</span>
            </p>
            <p v-if="refusal" class="banner fails queue-refusal" role="alert">
                <Icon name="failed" class="tone-fail" /><span class="banner-text">{{ refusal }}</span>
            </p>
            <p v-if="starts.refusal.value && !logins.length" class="banner fails queue-refusal" role="alert">
                <Icon name="failed" class="tone-fail" /><span class="banner-text">{{ starts.refusal.value }}</span>
            </p>
            <p v-if="starts.busy.value && starting" class="banner quiet" role="status">
                <Icon name="running" /><span class="banner-text"><b>Starting {{ starting }}.</b> Reel asks git and {{ forge?.service ?? 'the forge' }} first, which takes a few seconds.</span>
            </p>
            <p v-if="items.length && !queue.next" class="banner quiet">
                <Icon name="pause" /><span class="banner-text"><b>Nothing can start now.</b> {{ nothingNext(queue) }}</span>
            </p>
            <HeldSaid v-if="heldMost" :held="heldMost.held" :more="heldMost.more" :asking="holds.asking.value" :at="at" @again="holds.again()" />
            <p class="sr" role="status">{{ spoken }}</p>

            <div v-if="!any && !queue.error" class="empty">
                <h2>The queue is empty</h2>
                <p>The autopilot takes tasks from here, the most urgent first. Describe a task and add it to the queue.</p>
                <Link class="btn primary" :href="at + '/tasks/new'">New task</Link>
            </div>
            <template v-else-if="any">
                <QueueBoard v-if="board" :queue="queue" :autopilot="autopilot" :at="at" :starting="starts.busy.value ? starting : ''" :holds="holds.held.value" @open="toggle" @start="start" @pause="pause" @place="place" />
                <template v-else>
                    <section v-if="under.length" aria-labelledby="q-under">
                        <h2 id="q-under" class="queue-head">Under way <span class="c3">{{ under.length }}</span></h2>
                        <ul>
                            <QueueRow v-for="i in under" :key="i.id" under :item="i" :queue="queue" :autopilot="autopilot" :at="at" />
                        </ul>
                    </section>
                    <section v-for="s in all" :key="s.key" :aria-labelledby="'q-' + s.key">
                        <h2
                            :id="'q-' + s.key" class="queue-head" :class="{ none: !s.items.length, target: into === s.key }"
                            @dragover="hoverHead(s, $event)" @drop.prevent="drop((item) => dropInto(item, s))"
                        >
                            {{ s.title }} <span class="c3">{{ s.items.length }}</span>
                            <span v-if="s.epic" class="c2 queue-note">Reel does not take tasks of an epic yet.</span>
                            <span v-if="into === s.key && held && turned(dropInto(held, s))" class="queue-turn">{{ turned(dropInto(held, s)) }}</span>
                        </h2>
                        <TransitionGroup tag="ol" name="queue">
                            <QueueRow
                                v-for="i in s.items" :key="i.id" :item="i" :queue="queue" :autopilot="autopilot" :at="at"
                                :epic="s.epic" :open="linking === i.id" :first="!step(all, i, -1)" :last="!step(all, i, 1)"
                                :dragged="dragged === i.id" :mark="mark(i.id)" :turn="turn(i)" :held="holds.held.value[i.id]"
                                @toggle="toggle(i.id)" @pause="pause(i)" @move="move(i, $event)" @grab="dragged = i.id" @release="release"
                                @over="hover(i, $event)" @drop="drop((item) => dropOn(item, i, over.below))"
                            >
                                <QueueWaits
                                    v-if="linking === i.id" v-model:on="on" v-model:reason="reason" :item="i" :choices="choices(items, i)" :lacks="lacks"
                                    @add="depend(i)" @remove="undepend(i, $event)"
                                />
                            </QueueRow>
                        </TransitionGroup>
                    </section>
                </template>
                <div class="queue-foot c2">
                    <p v-if="finished.length">
                        Finished and still in the queue: {{ finished.join(', ') }}.{{ unreadable ? ' They can be cleared once ' + unreadable + ' can be read.' : '' }}
                    </p>
                    <button v-if="finished.length && !unreadable" type="button" class="btn" @click="prune">Clear finished</button>
                    <p v-if="queue.notQueued === 1">1 active task is not in the queue, so the autopilot does not take it.</p>
                    <p v-else-if="queue.notQueued">{{ queue.notQueued }} active tasks are not in the queue, so the autopilot does not take them.</p>
                </div>
                <Window v-if="asked" :title="'Run ' + asked.id + ' now?'" shade @close="asked = undefined">
                    <p>{{ passes(asked, queue) }}</p>
                    <div class="actions">
                        <button type="button" class="btn primary" @click="start(asked!, true)">Run it anyway</button>
                        <button type="button" class="btn ghost" @click="asked = undefined">Cancel</button>
                    </div>
                </Window>
                <Window v-if="logins.length" title="Choose an account" @close="logins = []">
                    <p v-if="starts.refusal.value" class="tone-fail" role="alert">{{ starts.refusal.value }}</p>
                    <ChooseAccount :logins="logins" :busy="starts.busy.value" @choose="starts.choose" />
                </Window>
                <Window v-if="board && opened" :key="opened.id" :title="opened.id" shade @close="linking = ''">
                    <p v-if="opened.title" class="c2">{{ opened.title }}</p>
                    <HeldLine v-if="holds.held.value[opened.id]" :held="holds.held.value[opened.id]!" :at="at" />
                    <QueueWaits
                        v-model:on="on" v-model:reason="reason" :item="opened" :choices="choices(items, opened)" :lacks="lacks"
                        @add="depend(opened)" @remove="undepend(opened, $event)"
                    />
                </Window>
            </template>
        </div>
    </AppLayout>
</template>
