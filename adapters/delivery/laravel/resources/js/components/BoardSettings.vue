<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ask, useAction } from '../actions'
import { policies, when, type Board, type BoardCall } from '../board'
import { useForge } from '../forge'
import { moment } from '../scripts'
import BoardToken from './BoardToken.vue'

/** The team's board as the default branch describes it, and the person's yes to exactly this. */
const props = defineProps<{ address: string }>()

const board = ref<Board | null>(null)
const unread = ref('')
/** A yes stands, maybe to a text the branch does not hold any more. */
const standing = ref(false)
async function read() {
    try {
        const got = await ask<{ board: Board | null; standing: boolean; error: string }>(props.address + '/settings/board')
        unread.value = got.error
        standing.value = got.standing
        board.value = got.board
    } catch {
        unread.value = 'The board could not be read. Reload the page to try again.'
    }
}
onMounted(read)

const { busy, refusal, post } = useAction()
const forge = useForge()
// The yes names the text that was shown: another one by now is refused, and shown.
const allow = () => post(props.address + '/settings/board/allow', { digest: board.value!.digest }, { onFinish: read })
const off = () => post(props.address + '/settings/board/off', {}, { onFinish: read })

// A word with a blank or a quote is quoted, so that the words of the command cannot be misread.
const command = computed(() => board.value!.command.map((word) => (/^[^\s"']+$/.test(word) ? word : JSON.stringify(word))).join(' '))
const listed = (list: string[] | null) => list?.join(', ') || 'none'

/** The requests to a tracker over HTTP as they are sent, but for the marks, in the order Reel makes them. */
const requests = computed(() => {
    const { http, read, move } = board.value!
    if (!http) return []
    const sent = (call: BoardCall) => call.request + (call.arguments && '\n' + call.arguments)
    return [
        { says: 'To learn whose your token is, it sends this and takes the name from', from: http.who.column, sent: sent(http.who) },
        { says: 'It sends this each time it looks at a card, so this request must change nothing. It takes the column from', from: read.column, sent: sent(read) },
        { says: 'To move a card it sends', from: '', sent: sent(move) },
    ]
})
</script>

<template>
    <section class="scripts" aria-labelledby="project-board">
        <h2 id="project-board">Board</h2>
        <p v-if="unread" class="tone-fail" role="alert">{{ unread }}</p>
        <p v-else-if="!board" class="c2" role="status">Reading the board</p>
        <p v-else-if="board.problem" class="tone-fail" role="alert">{{ board.problem }}</p>
        <p v-else-if="!board.found" class="c2">None. To have the cards of your team's board follow the runs, commit a section <code>board</code> in <code>.reel/process.yaml</code>.</p>
        <template v-else>
            <p v-if="board.allowed" class="c2">Allowed on {{ moment(board.allowedAt) }}. What happens in a run since then moves the card of its issue.</p>
            <p v-else-if="board.http" class="c2">Reel would ask this tracker over HTTP with your token and move the cards of your team's board there.</p>
            <p v-else class="c2">Reel would start this program on this Mac and move the cards of your team's board with it.</p>
            <BoardToken v-if="board.http && board.allowed && board.http.token.state !== 'unknown'" :address="address" :digest="board.digest" :http="board.http" @changed="read" />
            <p v-else-if="board.http?.token.reason" class="tone-fail" role="alert">{{ board.http.token.reason }}</p>
            <dl class="pairs board-pairs">
                <template v-if="board.http">
                    <dt>Tracker</dt>
                    <dd><code>{{ board.http.address }}</code></dd>
                    <dt>Your token goes in</dt>
                    <dd><code>{{ board.http.header }}</code></dd>
                </template>
                <template v-else>
                    <dt>Program</dt>
                    <dd><code>{{ command }}</code></dd>
                    <dt>Hosts</dt>
                    <dd>{{ listed(board.hosts) }}</dd>
                    <dt>Files it reads</dt>
                    <dd>{{ listed(board.reads) }}</dd>
                </template>
                <dt>Columns</dt>
                <dd>{{ listed(board.columns) }}</dd>
                <template v-if="board.ids">
                    <dt>Their ids</dt>
                    <dd>{{ listed(board.columns.map((c) => c + ': ' + board!.ids![c])) }}</dd>
                </template>
                <dt>Policy</dt>
                <dd data-policy>{{ policies[board.policy] ?? board.policy }}</dd>
                <template v-for="m in board.moves" :key="m.event + m.stage">
                    <dt>{{ when(m, forge.request) }}</dt>
                    <dd>{{ m.column }}</dd>
                </template>
            </dl>
            <template v-for="r in requests" :key="r.says">
                <p class="c2">{{ r.says }}<template v-if="r.from">{{ ' ' }}<code>{{ r.from }}</code></template>:</p>
                <pre class="script-text"><code>{{ r.sent }}</code></pre>
            </template>
            <template v-if="!board.http">
                <p class="c2">To read a card it calls <code>{{ board.read.tool }}</code> and takes the column from <code>{{ board.read.column }}</code>:</p>
                <pre class="script-text"><code>{{ board.read.arguments }}</code></pre>
                <p class="c2">To move one it calls <code>{{ board.move.tool }}</code>:</p>
                <pre class="script-text"><code>{{ board.move.arguments }}</code></pre>
            </template>
            <template v-if="!board.allowed && board.http?.token.state !== 'unknown'">
                <p v-if="board.http?.token.state === 'saved'" class="script-warning">
                    A token for this address is saved<template v-if="board.http.token.as">, as {{ board.http.token.as }}</template>. Reel uses it at once.
                </p>
                <p class="script-warning">
                    The whole team sees the cards move, {{ board.http ? 'in your name' : 'in the name of the login this program uses' }}. Reel does not see the tasks of the same issue in
                    other clones, so a card may be moved on while a colleague still works on that issue. If this text changes, Reel asks again.
                    <template v-if="standing">What happened since your first yes and has moved no card yet counts by this text too.</template>
                </p>
                <button type="button" class="btn primary" :disabled="busy" @click="allow">Allow these moves</button>
            </template>
        </template>
        <p v-if="refusal" class="tone-fail" role="alert">{{ refusal }}</p>
        <template v-if="standing">
            <p v-if="!board?.allowed" class="c2 script-warning">An earlier text is still allowed: it moves cards again if the default branch returns to it.</p>
            <button type="button" class="btn" :disabled="busy" @click="off">Turn off</button>
        </template>
    </section>
</template>
