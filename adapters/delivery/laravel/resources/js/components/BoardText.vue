<script setup lang="ts">
/** All that a yes to a board covers: what is asked, with what, the columns and what leads to them. */
import { computed } from 'vue'
import { policies, when, type Board, type BoardCall } from '../board'
import { useForge } from '../forge'

const props = defineProps<{ board: Board }>()
const forge = useForge()

// A word with a blank or a quote is quoted, so that the words of the command cannot be misread.
const command = computed(() => props.board.command.map((word) => (/^[^\s"']+$/.test(word) ? word : JSON.stringify(word))).join(' '))
const listed = (list: string[] | null) => list?.join(', ') || 'none'

/** The requests to a tracker over HTTP as they are sent, but for the marks, in the order Reel makes them. */
const requests = computed(() => {
    const { http, read, move } = props.board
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
            <dd>{{ listed(board.columns.map((c) => c + ': ' + board.ids![c])) }}</dd>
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
</template>
