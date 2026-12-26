<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { tell } from '../actions'
import AppLayout from '../components/AppLayout.vue'
import NoData from '../components/NoData.vue'
import Terminal from '../components/Terminal.vue'
import WaitingList from '../components/WaitingList.vue'
import { moment, money } from '../format'
import { frameProps, useLive } from '../socket'
import { useTerminal, type Ticket } from '../terminal'
import type { ConversationLink, ConversationRow, Frame, Spent, WaitingList as List } from '../types'

/**
 * The conversations of a project: the past ones, the terminal of the one held here, and beside it
 * what waits for the person. A conversation lives as long as this page does.
 */
const props = defineProps<Frame & { sessions: ConversationRow[]; spent: Spent; list: List; unavailable: string }>()

const connection = useLive({
    project: props.project.id,
    run: () => '',
    request: () => ({ only: [...frameProps, 'list', 'sessions', 'spent'] }),
})

/** The conversation the next terminal goes on from, "" for none. */
let previous = ''
// The agent leaves no result: what it did stands in the list and in "Waiting for you".
const terminal = useTerminal(
    (signal) => tell<Ticket>('/projects/' + props.project.id + '/conversations/talk', signal, { continue: previous }),
    () => {},
)
const { state, why, notice, session } = terminal
const working = computed(() => state.value === 'opening' || state.value === 'working')

function start(from = '') {
    previous = from
    terminal.open()
}

const at = computed(() => '/projects/' + props.project.id)
const when = (name: string) => {
    const row = props.sessions.find((s) => s.name === name)
    return row ? moment(row.startedAt) : ''
}
const ended = (s: ConversationRow) => (s.live ? 'open' : s.end === 'not started' ? 'did not start' : s.end)
const linked = (l: ConversationLink) =>
    l.kind === 'run'
        ? { text: 'Run of ' + l.task, href: at.value + '/runs/' + l.run }
        : l.kind === 'proposal'
          ? { text: 'A proposal', href: at.value + '/waiting' }
          : { text: 'Task ' + l.task, href: at.value + '/queue' }

const closer = ref<HTMLButtonElement>()

// A browser asks before a reload or a closed tab while there is an agent to lose.
function ask(event: BeforeUnloadEvent) {
    if (!terminal.busy()) return
    event.preventDefault()
    event.returnValue = ''
}
// The page of another project is this one with other props: the agent was of the one before.
watch(() => props.project.id, () => terminal.close())
onMounted(() => {
    window.addEventListener('beforeunload', ask)
    window.addEventListener('pagehide', terminal.leave)
})
onBeforeUnmount(() => {
    window.removeEventListener('beforeunload', ask)
    window.removeEventListener('pagehide', terminal.leave)
    terminal.close()
})
</script>

<!-- What an agent wrote is interpolated only, never markup. -->
<template>
    <AppLayout :frame="$props" :connection="connection" section="conversations">
        <template #title><h1>Conversations</h1></template>
        <div class="talks">
            <section class="talks-past" aria-label="Past conversations">
                <p v-if="spent.counted" class="talks-spent c2">
                    Last 30 days: <template v-if="spent.counted > spent.missing">{{ money(spent.usd) }}</template><NoData v-else why="The CLI did not say what they cost" /><template v-if="spent.missing && spent.counted > spent.missing">, {{ spent.missing }} with no data</template>
                    — estimate, apart from runs
                </p>
                <ul>
                    <li v-for="s in sessions" :key="s.name" class="talk-row">
                        <p class="talk-head">
                            <b>{{ moment(s.startedAt) }}</b>
                            <span class="c2">{{ ended(s) }}</span>
                            <span v-if="!s.live" class="talk-cost-of c2">
                                <template v-if="s.cost !== null">{{ money(s.cost) }} estimated</template>
                                <NoData v-else why="The CLI did not say what it cost" />
                            </span>
                        </p>
                        <p v-if="s.previous && when(s.previous)" class="c3">Goes on from {{ when(s.previous) }}.</p>
                        <p v-if="s.links.length" class="talk-links">
                            <Link v-for="l in s.links" :key="l.kind + l.task + l.run" :href="linked(l).href">{{ linked(l).text }}</Link>
                        </p>
                        <button v-if="s.continue" type="button" class="btn small" :disabled="working || !!unavailable" @click="start(s.name)">Continue</button>
                        <p v-else-if="s.why" class="c3">{{ s.why }}<template v-if="s.continuedIn && when(s.continuedIn)"> ({{ when(s.continuedIn) }})</template></p>
                    </li>
                </ul>
            </section>

            <section class="talks-main" aria-label="Conversation">
                <div v-if="state === 'none' && !sessions.length" class="empty">
                    <h2>No conversations yet</h2>
                    <p>Talk with an agent about the project. It files tasks and starts runs through Reel, and changes no file.</p>
                </div>
                <p v-if="state === 'opening'" class="c2" role="status">Starting the agent. Reel makes a copy of the project first.</p>
                <p v-if="state === 'lost'" class="tone-fail" role="alert">The connection broke, so Reel stopped the agent.</p>
                <p v-if="state === 'failed' || state === 'broken-off'" class="tone-fail" role="alert">{{ why }}</p>
                <p v-if="notice" role="status">{{ notice }}</p>
                <Terminal v-if="state !== 'none' && state !== 'failed'" :key="session" :terminal="terminal" @leave="closer?.focus()" />
                <p v-if="state === 'ended'" class="c2" role="status">The conversation ended.</p>
                <div class="actions">
                    <button v-if="!working" type="button" class="btn primary" :disabled="!!unavailable" @click="start()">Start a conversation</button>
                    <button v-if="state !== 'none'" ref="closer" type="button" class="btn ghost" @click="terminal.close()">
                        {{ working ? 'End the conversation' : 'Close' }}
                    </button>
                </div>
                <p v-if="unavailable" class="c3">{{ unavailable }}</p>
            </section>

            <section class="talks-waiting" aria-label="Waiting for you">
                <h2 class="queue-head">Waiting for you</h2>
                <WaitingList :project="project.id" :list="list" />
            </section>
        </div>
    </AppLayout>
</template>
