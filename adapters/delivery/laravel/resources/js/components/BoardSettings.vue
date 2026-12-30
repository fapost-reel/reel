<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { ask, useAction } from '../actions'
import { teamSees, type Board } from '../board'
import { moment } from '../scripts'
import type { TeamChange } from '../settings'
import BoardSetup from './BoardSetup.vue'
import BoardText from './BoardText.vue'
import BoardToken from './BoardToken.vue'
import TeamChangeState from './TeamChangeState.vue'

/** The team's board as the default branch describes it, and the person's yes to exactly this. */
const props = defineProps<{
    address: string
    /** The section that was sent last from here. */
    change?: TeamChange | null
}>()

const board = ref<Board | null>(null)
const unread = ref('')
/** A yes stands, maybe to a text the branch does not hold any more. */
const standing = ref(false)
/** Whether this Reel sets a board up; "asked" says that a project was asked for in a tracker and nobody knows how that ended. */
const offered = ref<'' | 'free' | 'asked'>('')
const setting = ref(false)
async function read() {
    try {
        const got = await ask<{ board: Board | null; standing: boolean; setup: typeof offered.value; error: string }>(props.address + '/settings/board')
        unread.value = got.error
        standing.value = got.standing
        board.value = got.board
        offered.value = got.setup
        if (got.setup === 'asked') setting.value = true
    } catch {
        unread.value = 'The board could not be read. Reload the page to try again.'
    }
}
onMounted(read)
// The default branch is another once the section is merged.
watch(() => props.change?.state, (now, was) => now === 'merged' && was && read())

/** The section is on its way to the default branch, which describes no board yet. */
const waits = computed(() => (board.value && !board.value.found && !board.value.problem && props.change && props.change.state !== 'merged' ? props.change : null))

const { busy, refusal, post } = useAction()
// The yes names the text that was shown: another one by now is refused, and shown.
const allow = () => post(props.address + '/settings/board/allow', { digest: board.value!.digest }, { onFinish: read })
const off = () => post(props.address + '/settings/board/off', {}, { onFinish: read })
</script>

<template>
    <section class="scripts" aria-labelledby="project-board">
        <h2 id="project-board">Board</h2>
        <p v-if="unread" class="tone-fail" role="alert">{{ unread }}</p>
        <p v-else-if="!board" class="c2" role="status">Reading the board</p>
        <p v-else-if="board.problem" class="tone-fail" role="alert">{{ board.problem }}</p>
        <template v-else-if="!board.found">
            <template v-if="waits">
                <TeamChangeState :change="waits" :retry="false" :busy="busy" />
                <p v-if="standing">You allowed this board. Cards move once this text is on the default branch.</p>
            </template>
            <p v-else class="c2">
                None. To have the cards of your team's board follow the runs, <template v-if="offered">set it up here or </template>commit a section <code>board</code> in <code>.reel/process.yaml</code>.
            </p>
            <template v-if="offered && !waits?.underWay">
                <BoardSetup v-if="setting" :address="address" @close="setting = false" @sent="(setting = false), read()" />
                <button v-else type="button" class="btn" @click="setting = true">Set up a board</button>
            </template>
        </template>
        <template v-else>
            <p v-if="board.allowed" class="c2">Allowed on {{ moment(board.allowedAt) }}. What happens in a run since then moves the card of its issue.</p>
            <p v-else-if="board.http" class="c2">Reel would ask this tracker over HTTP with {{ board.http.from ? `the token ${board.http.from} holds for you` : 'your token' }} and move the cards of your team's board there.</p>
            <p v-else class="c2">Reel would start this program on this Mac and move the cards of your team's board with it.</p>
            <BoardToken v-if="board.http && board.allowed && board.http.token.state !== 'unknown'" :address="address" :digest="board.digest" :http="board.http" @changed="read" />
            <p v-else-if="board.http?.token.reason" class="tone-fail" role="alert">{{ board.http.token.reason }}</p>
            <BoardText :board="board" />
            <template v-if="!board.allowed && board.http?.token.state !== 'unknown'">
                <p v-if="board.http?.token.state === 'saved'" class="script-warning">
                    A token for this address is saved<template v-if="board.http.token.as">, as {{ board.http.token.as }}</template>. Reel uses it at once.
                </p>
                <p class="script-warning">
                    {{ teamSees(!!board.http) }}
                    <template v-if="standing">What happened since your first yes and has moved no card yet counts by this text too.</template>
                </p>
                <button type="button" class="btn primary" :disabled="busy" @click="allow">Allow these moves</button>
            </template>
        </template>
        <p v-if="refusal" class="tone-fail" role="alert">{{ refusal }}</p>
        <template v-if="standing">
            <p v-if="!board?.allowed && !waits" class="c2 script-warning">An earlier text is still allowed: it moves cards again if the default branch returns to it.</p>
            <button type="button" class="btn" :disabled="busy" @click="off">Turn off</button>
        </template>
    </section>
</template>
