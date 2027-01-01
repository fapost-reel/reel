<script setup lang="ts">
import { trustBar, whyUntrusted } from '../trust'
import { Link, router } from '@inertiajs/vue3'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type { MenuItem } from '../menu'
import { tell } from '../actions'
import AppLayout from '../components/AppLayout.vue'
import Icon, { type IconName } from '../components/Icon.vue'
import Menu from '../components/Menu.vue'
import NoData from '../components/NoData.vue'
import Terminal from '../components/Terminal.vue'
import { minutes, moment, money } from '../format'
import { frameProps, useLive } from '../socket'
import { useTerminal, type Ticket } from '../terminal'
import { short } from '../view'
import ViewSwitch from '../components/ViewSwitch.vue'
import type { ConversationLink, ConversationRow, Frame, Spent } from '../types'

/**
 * The conversations of a project: those that are open and the terminal of the one chosen. One that is
 * closed is kept out of sight until the person asks for it. A conversation lives in the daemon: this
 * page connects to the one that is chosen, leaves it by choosing another or going away, and ends it only
 * by a press.
 */
const props = defineProps<Frame & { sessions: ConversationRow[]; spent: Spent; unavailable: string }>()

const connection = useLive({
    project: props.project.id,
    run: () => '',
    request: () => ({ only: [...frameProps, 'sessions', 'spent'] }),
})

/** The conversation the next terminal goes on from, and the live one it returns to; "" for none. */
let previous = ''
const returning = ref('')
// The agent leaves no result: what it did stands in the list and among what was proposed.
const terminal = useTerminal(
    (signal) => tell<Ticket>(at.value + '/conversations/talk', signal, returning.value ? { attach: returning.value } : { continue: previous, ...(short.value && { short: true }) }),
    () => {},
)
const { state, why, notice, session, talk } = terminal
const working = computed(() => state.value === 'opening' || state.value === 'working')

function open(from: string, live: string) {
    previous = from
    returning.value = live
    terminal.close()
    terminal.open()
}
const start = (from = '') => {
    selected.value = ''
    open(from, '')
}
/** A live conversation this page does not work in yet. */
const returnTo = (name: string) => open('', name)

/** The rows are read again: who has which conversation is told by no event. */
const reread = () => router.reload({ only: ['sessions', 'spent'] })

/** The row the person chose; one that was started here is chosen once it has a name. */
const selected = ref('')
watch(talk, (name) => name && (selected.value = name))
watch(state, (now) => now === 'working' && reread())
const chosen = computed(() => props.sessions.find((s) => s.name === selected.value))
/** A live one opens at once; the one left goes on in the daemon. A past one starts an agent, so it waits for a press. */
function select(s: ConversationRow) {
    refusal.value = ''
    const already = here(s) || (state.value === 'opening' && returning.value === s.name)
    selected.value = s.name
    if (already) return
    if (s.live && !props.unavailable) returnTo(s.name)
    else terminal.close(reread)
}

/** Why a conversation was not ended. */
const refusal = ref('')
async function end(name: string) {
    refusal.value = ''
    // With no name yet there is nothing to end: the ticket is given up.
    if (!name) return terminal.close()
    try {
        const { error } = await tell<{ error: string }>(at.value + '/conversations/' + encodeURIComponent(name) + '/end', new AbortController().signal, {})
        if (!error) return
        refusal.value = error
        // Asked before its socket was there.
        if (state.value === 'opening' && talk.value === name) terminal.close()
    } catch (failed) {
        refusal.value = failed instanceof TypeError ? 'Reel does not answer.' : (failed as Error).message
    }
    reread()
}

const at = computed(() => '/projects/' + props.project.id)
/** This page has the conversation. */
const here = (s: ConversationRow) => working.value && talk.value === s.name
const when = (name: string) => {
    const row = props.sessions.find((s) => s.name === name)
    return row ? moment(row.startedAt) : ''
}
/**
 * What a conversation is known by: the tasks its agent acted on, for it begins with none and may end with
 * none; before that what the person first said, which is kept nowhere, so a closed one goes by its day.
 */
function about(s: ConversationRow): string {
    const tasks = [...new Set(s.links.map((l) => l.task).filter(Boolean))]
    if (!tasks.length) return s.live ? s.alive?.topic || 'New conversation' : moment(s.startedAt)
    return tasks.slice(0, 2).join(', ') + (tasks.length > 2 ? ' +' + (tasks.length - 2) : '')
}
/** Whole in the tooltip, for a row cuts it, with the day it began. */
const began = (s: ConversationRow) => (s.alive?.topic ? s.alive.topic + '\n' : '') + 'Started ' + moment(s.startedAt)
const ended = (s: ConversationRow) => (s.live ? 'open' : s.end === 'not started' ? 'did not start' : s.end)
const linked = (l: ConversationLink) =>
    l.kind === 'run'
        ? { text: 'Run of ' + l.task, href: at.value + '/runs/' + l.run }
        : l.kind === 'proposal'
          ? { text: 'A proposal', href: at.value + (l.run ? '/runs/' + l.run : '/' + (l.place || 'queue')) }
          : { text: 'Task ' + l.task, href: at.value + '/queue' }

const active = computed(() => props.sessions.filter((s) => s.live))
const closed = computed(() => props.sessions.filter((s) => !s.live))
/** The closed ones are on the list too. */
const archive = ref(false)
const shown = computed(() => [
    { name: '', rows: active.value },
    ...(archive.value ? [{ name: 'Closed', rows: closed.value }] : []),
])
const listMenu = computed<MenuItem[]>(() => (closed.value.length ? [{ name: archive.value ? 'Hide the closed ones' : 'Show the closed ones (' + closed.value.length + ')', act: () => (archive.value = !archive.value) }] : []))

// Whose turn it is is told by no event of the journal, so it is asked for while a conversation is open.
const looks = setInterval(() => !document.hidden && active.value.length && reread(), 5000)
onBeforeUnmount(() => clearInterval(looks))

const menu = (s: ConversationRow): MenuItem[] => [
    ...s.links.map((l) => ({ name: linked(l).text, href: linked(l).href })),
    ...(s.live ? [{ name: 'End the conversation', danger: true, act: () => void end(s.name) }] : []),
]
/** Where a live one is, said by its icon and in the tooltip; what a past one came to, on a line of its own. */
function where(s: ConversationRow): string {
    if (!s.live) return ended(s)
    const seen = here(s) ? 'Open here' : s.alive?.attached ? 'Open in another tab' : s.alive?.aloneEndsAt ? 'Goes on by itself until ' + minutes(Date.parse(s.alive.aloneEndsAt)) : ''
    return [s.alive?.waits ? 'Waits for your answer' : 'The agent works', seen].filter(Boolean).join(' · ')
}

/** The icon says it all, but for a conversation that did not end as it should. */
const oneLine = (s: ConversationRow) => s.live || s.end === 'closed'
/** The icons and the colours of the runs, so that one sign means one thing everywhere. */
function mark(s: ConversationRow): { icon: IconName; tone: string } {
    if (s.live) return s.alive?.waits ? { icon: 'waiting', tone: 'tone-wait' } : { icon: 'running', tone: 'tone-run' }
    return { icon: s.end === 'closed' ? 'completed' : 'cancelled', tone: 'c3' }
}

const list = ref<HTMLElement>()
/** Out of the terminal by the keys: to the row it belongs to. */
const leaveKeys = () => (list.value?.querySelector<HTMLElement>('[aria-current="true"]') ?? list.value?.querySelector<HTMLElement>('button'))?.focus()

// The page of another project is this one with other props: the conversation was of the one before.
watch(() => props.project.id, () => {
    selected.value = ''
    terminal.close()
})
onMounted(() => window.addEventListener('pagehide', terminal.leave))
onBeforeUnmount(() => {
    window.removeEventListener('pagehide', terminal.leave)
    terminal.close()
})
</script>

<!-- What an agent wrote is interpolated only, never markup. -->
<template>
    <AppLayout :frame="$props" :connection="connection" section="conversations" bare>
        <template #title><h1>Conversations</h1><span class="c2">{{ project.name }}</span></template>
        <div class="talks">
            <section ref="list" class="talks-past" aria-label="Conversations">
                <div class="talks-new">
                    <button type="button" class="btn primary" :disabled="state === 'opening' || !!unavailable || !!whyUntrusted(project.trust)" :aria-describedby="whyUntrusted(project.trust) ? trustBar : undefined" @click="start()">New conversation</button>
                    <Menu :items="listMenu" label="the conversations" />
                    <ViewSwitch />
                    <p v-if="unavailable" class="c3">{{ unavailable }}</p>
                </div>
                <template v-for="part in shown" :key="part.name">
                    <h2 v-if="part.name" class="queue-head">{{ part.name }}</h2>
                    <ul>
                        <li v-for="s in part.rows" :key="s.name" class="talk-row" :class="{ chosen: s.name === selected }">
                            <button type="button" class="talk-pick" :aria-current="s.name === selected || undefined" :title="[s.live && where(s), began(s)].filter(Boolean).join('\n')" @click="select(s)">
                                <span class="talk-head"><Icon :name="mark(s).icon" :class="mark(s).tone" /><b :class="{ c2: about(s) === 'New conversation' }">{{ about(s) }}</b><span v-if="oneLine(s)" class="sr">{{ where(s) }}</span></span>
                                <span v-if="!oneLine(s)" class="c3">{{ where(s) }}</span>
                            </button>
                            <Menu :items="menu(s)" :label="'the conversation about ' + about(s)" />
                        </li>
                    </ul>
                </template>
                <p v-if="!active.length && sessions.length" class="talks-spent c3">None is open.</p>
                <p v-if="spent.counted" class="talks-spent c3">
                    Last 30 days: <template v-if="spent.counted > spent.missing">{{ money(spent.usd) }}</template><NoData v-else why="The CLI did not say what they cost" /><template v-if="spent.missing && spent.counted > spent.missing">, {{ spent.missing }} with no data</template>
                    — estimate, apart from runs
                </p>
            </section>

            <section class="talks-main" aria-label="Conversation">
                <div v-if="state === 'none' && !chosen" class="empty">
                    <h2>{{ active.length ? 'Choose a conversation' : sessions.length ? 'No open conversation' : 'No conversations yet' }}</h2>
                    <p>{{ active.length ? 'It goes on where it is. Or start a new one.' : sessions.length ? 'Start a new one. The closed ones are behind the three dots.' : 'Talk with an agent about the project. It files tasks and starts runs through Reel, and changes no file.' }}</p>
                </div>
                <div v-if="chosen" class="talk-told">
                    <h2 :title="began(chosen)">{{ about(chosen) }}</h2>
                    <p class="c2">
                        <template v-if="chosen.alive">Ends at {{ minutes(Date.parse(chosen.alive.endsAt)) }} at the latest · <template v-if="chosen.alive.spent !== null">{{ money(chosen.alive.spent) }} so far, estimated</template><NoData v-else why="The CLI has not said what it cost" /></template>
                        <template v-else-if="!chosen.live">{{ ended(chosen) }} · <template v-if="chosen.cost !== null">{{ money(chosen.cost) }} estimated</template><NoData v-else why="The CLI did not say what it cost" /></template>
                        <template v-if="chosen.previous && when(chosen.previous)"> · goes on from {{ when(chosen.previous) }}</template>
                    </p>
                </div>
                <p v-if="state === 'opening'" class="c2" role="status">{{ returning ? 'Opening the conversation.' : 'Starting the agent. Reel makes a copy of the project first.' }}</p>
                <p v-if="state === 'lost'" class="tone-fail" role="alert">The connection broke. The conversation goes on without a page.</p>
                <p v-if="state === 'detached'" class="tone-fail" role="alert">{{ why }} The conversation goes on without this page.</p>
                <p v-if="state === 'taken'" role="status">Another tab opened this conversation.</p>
                <p v-if="refusal" class="tone-fail" role="alert">{{ refusal }}</p>
                <p v-if="state === 'failed' || state === 'broken-off'" class="tone-fail" role="alert">{{ why }}</p>
                <p v-if="notice" role="status">{{ notice }}</p>
                <Terminal v-if="state !== 'none' && state !== 'failed'" :key="session" :terminal="terminal" @leave="leaveKeys" />
                <p v-if="state === 'ended'" class="c2" role="status">The conversation ended.</p>
                <template v-if="chosen && !chosen.live && !working">
                    <p v-if="chosen.links.length" class="talk-links">
                        <Link v-for="l in chosen.links" :key="l.kind + l.task + l.run" :href="linked(l).href">{{ linked(l).text }}</Link>
                    </p>
                    <p v-if="!chosen.continue && chosen.why" class="c2">{{ chosen.why }}<template v-if="chosen.continuedIn && when(chosen.continuedIn)"> ({{ when(chosen.continuedIn) }})</template></p>
                </template>
                <div class="actions">
                    <button v-if="talk && state === 'taken'" type="button" class="btn primary" @click="returnTo(talk)">Open here</button>
                    <button v-else-if="talk && (state === 'lost' || state === 'detached')" type="button" class="btn primary" @click="returnTo(talk)">Open again</button>
                    <button v-else-if="state === 'opening' && !talk && !returning" type="button" class="btn ghost" @click="terminal.close()">Cancel</button>
                    <button v-else-if="chosen?.continue && !working" type="button" class="btn primary" :disabled="!!unavailable || !!whyUntrusted(project.trust)" :aria-describedby="whyUntrusted(project.trust) ? trustBar : undefined" @click="start(chosen.name)">Continue</button>
                </div>
            </section>
        </div>
    </AppLayout>
</template>
