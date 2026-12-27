<script setup lang="ts">
import { Link, router } from '@inertiajs/vue3'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { tell } from '../actions'
import AppLayout from '../components/AppLayout.vue'
import NoData from '../components/NoData.vue'
import Terminal from '../components/Terminal.vue'
import WaitingList from '../components/WaitingList.vue'
import { minutes, moment, money } from '../format'
import { frameProps, useLive } from '../socket'
import { useTerminal, type Ticket } from '../terminal'
import type { ConversationLink, ConversationRow, Frame, Spent, WaitingList as List } from '../types'

/**
 * The conversations of a project: the past ones, the terminal of the one held here, and beside it
 * what agents proposed; what else waits for the person stands in its run. A conversation lives in the daemon: this page connects to it, leaves it by
 * closing or going away, and ends it only by a press.
 */
const props = defineProps<Frame & { sessions: ConversationRow[]; spent: Spent; list: List; unavailable: string }>()

/** What an agent proposed, with the stop it is about; null when there is none. */
const proposed = computed<List | null>(() => {
    const { important, rest, outdated, decided } = props.list
    const about = (items: List['rest']) => items.filter((i) => i.proposals.length)
    const list = { important: about(important), rest: about(rest), outdated, decided }
    return list.important.length + list.rest.length + outdated.length + decided.length ? list : null
})

const connection = useLive({
    project: props.project.id,
    run: () => '',
    request: () => ({ only: [...frameProps, 'list', 'sessions', 'spent'] }),
})

/** The conversation the next terminal goes on from, and the live one it returns to; "" for none. */
let previous = ''
let returning = ''
// The agent leaves no result: what it did stands in the list and among what was proposed.
const terminal = useTerminal(
    (signal) => tell<Ticket>(at.value + '/conversations/talk', signal, returning ? { attach: returning } : { continue: previous }),
    () => {},
)
const { state, why, notice, session, talk } = terminal
const working = computed(() => state.value === 'opening' || state.value === 'working')

function open(from: string, live: string) {
    previous = from
    returning = live
    terminal.close()
    terminal.open()
}
const start = (from = '') => open(from, '')
/** A live conversation this page does not work in yet. */
const returnTo = (name: string) => open('', name)

/** The rows are read again: who has which conversation is told by no event. */
const reread = () => router.reload({ only: ['sessions', 'spent'] })
/** Leaves the conversation as it is. */
const leave = () => terminal.close(reread)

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
const ended = (s: ConversationRow) => (s.live ? 'open' : s.end === 'not started' ? 'did not start' : s.end)
const linked = (l: ConversationLink) =>
    l.kind === 'run'
        ? { text: 'Run of ' + l.task, href: at.value + '/runs/' + l.run }
        : l.kind === 'proposal'
          ? { text: 'A proposal', href: at.value + '/conversations#proposals' }
          : { text: 'Task ' + l.task, href: at.value + '/queue' }

const closer = ref<HTMLButtonElement>()

// The page of another project is this one with other props: the conversation was of the one before.
watch(() => props.project.id, () => terminal.close())
onMounted(() => window.addEventListener('pagehide', terminal.leave))
onBeforeUnmount(() => {
    window.removeEventListener('pagehide', terminal.leave)
    terminal.close()
})
</script>

<!-- What an agent wrote is interpolated only, never markup. -->
<template>
    <AppLayout :frame="$props" :connection="connection" section="conversations">
        <template #title><h1>Conversations</h1></template>
        <div class="talks" :class="{ two: !proposed }">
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
                        <template v-if="s.alive">
                            <p class="c2">
                                <template v-if="here(s)">Open here</template>
                                <template v-else-if="s.alive.attached">Open in another tab</template>
                                <template v-else-if="s.alive.aloneEndsAt">No page: it ends at {{ minutes(Date.parse(s.alive.aloneEndsAt)) }} unless you open it</template>
                            </p>
                            <p class="c3">Ends at {{ minutes(Date.parse(s.alive.endsAt)) }} at the latest ·
                                <template v-if="s.alive.spent !== null">{{ money(s.alive.spent) }} so far, estimated</template>
                                <NoData v-else why="The CLI has not said what it cost" />
                            </p>
                            <div class="actions">
                                <button type="button" class="btn small" :disabled="here(s) || !!unavailable" @click="returnTo(s.name)">Open</button>
                                <button type="button" class="btn small ghost" @click="end(s.name)">End</button>
                            </div>
                        </template>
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
                <p v-if="state === 'lost'" class="tone-fail" role="alert">The connection broke. The conversation goes on without a page.</p>
                <p v-if="state === 'detached'" class="tone-fail" role="alert">{{ why }} The conversation goes on without this page.</p>
                <p v-if="state === 'taken'" role="status">Another tab opened this conversation.</p>
                <p v-if="refusal" class="tone-fail" role="alert">{{ refusal }}</p>
                <p v-if="state === 'failed' || state === 'broken-off'" class="tone-fail" role="alert">{{ why }}</p>
                <p v-if="notice" role="status">{{ notice }}</p>
                <Terminal v-if="state !== 'none' && state !== 'failed'" :key="session" :terminal="terminal" @leave="closer?.focus()" />
                <p v-if="state === 'ended'" class="c2" role="status">The conversation ended.</p>
                <div class="actions">
                    <button v-if="talk && state === 'taken'" type="button" class="btn primary" @click="returnTo(talk)">Open here</button>
                    <button v-else-if="talk && (state === 'lost' || state === 'detached')" type="button" class="btn primary" @click="returnTo(talk)">Open again</button>
                    <button v-else-if="!working" type="button" class="btn primary" :disabled="!!unavailable" @click="start()">Start a conversation</button>
                    <button v-if="state !== 'none'" ref="closer" type="button" class="btn ghost" @click="leave">Close</button>
                    <button v-if="working" type="button" class="btn ghost" @click="end(talk)">End the conversation</button>
                </div>
                <p v-if="unavailable" class="c3">{{ unavailable }}</p>
            </section>

            <section v-if="proposed" id="proposals" class="talks-waiting" aria-label="Proposed by agents">
                <h2 class="queue-head">Proposed by agents</h2>
                <WaitingList :project="project.id" :list="proposed" />
            </section>
        </div>
    </AppLayout>
</template>
