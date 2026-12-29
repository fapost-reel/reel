<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { computed, onMounted, ref } from 'vue'
import { ask } from '../actions'
import { asks, goes, type Board } from '../board'
import { useForge } from '../forge'
import { moment } from '../format'
import type { BoardCard, Reviews } from '../types'
import CopyId from './CopyId.vue'
import Icon from './Icon.vue'

/** The cards of the issues that runs carry, in the columns of the team's board. */
const props = defineProps<{ board: Reviews['board']; address: string }>()

const forge = useForge()

/** Those of the board, then one for each name it does not list, so that no card is lost. */
const columns = computed(() => {
    const { columns, cards } = props.board
    const others = cards.map((c) => c.column).filter((c, i, all) => c && !columns.includes(c) && all.indexOf(c) === i)
    const of = (name: string, is: (c: BoardCard) => boolean) => ({ name, cards: cards.filter(is) })
    return [
        ...[...columns, ...others].map((name) => of(name, (c) => c.column === name)),
        ...[of('Not read yet', (c) => !c.column && !c.idle), of('Not followed yet', (c) => !c.column && c.idle)].filter((c) => c.cards.length),
    ]
})

/** The default branch describes another board than the one the person allowed, or none that can be taken. Then no card is read, and nothing records that. */
const branch = ref<'other' | 'none' | 'sent' | ''>('')
onMounted(async () => {
    if (!props.board.allowed) return
    try {
        const got = await ask<{ board: Board | null; error: string }>(props.address + '/settings/board')
        if (got.error || got.board?.allowed) return
        const none = !got.board?.found && !got.board?.problem
        branch.value = got.board?.found && !got.board.problem ? 'other' : none && props.board.sent ? 'sent' : 'none'
    } catch {
        // A branch that cannot be read says nothing of its text, and the silence of the board is said at the cards.
    }
})
</script>

<!-- The names of columns are the board's: interpolated only, never markup. -->
<template>
    <section aria-label="Your cards">
        <h2>Your cards</h2>
        <p v-if="!board.allowed" class="c2">Reel follows no board in this project. You allow it in <Link :href="address + '/settings'">Settings</Link>.</p>
        <p v-else-if="board.error" class="c2">{{ board.error }}</p>
        <template v-else>
            <p v-if="branch" class="banner quiet">
                <Icon name="unknown" />
                <span v-if="branch === 'none'" class="banner-text">The default branch describes no board that Reel can take, so no card is read. <Link :href="address + '/settings'">Settings</Link> says more.</span>
                <span v-else-if="branch === 'sent'" class="banner-text">
                    The board you allowed is not on the default branch yet, so no card is read.
                    <a v-if="board.sent?.url.startsWith('https://')" :href="board.sent.url" target="_blank" rel="noreferrer">{{ forge.Request }} {{ forge.sigil }}{{ board.sent.number }}</a>
                    <template v-else><Link :href="address + '/settings#team'">Settings</Link> says where it is.</template>
                </span>
                <span v-else class="banner-text">The board on the default branch is not the one you allowed, so no card is read until you allow it in <Link :href="address + '/settings'">Settings</Link>.</span>
            </p>
            <p v-if="!board.cards.length && !board.over" class="c2">No run carries an issue of the board</p>
            <div v-if="board.cards.length" class="board" tabindex="0" role="region" aria-label="Columns of the board">
                <div v-for="c in columns" :key="c.name" class="board-column">
                    <h3>{{ c.name }} <span class="c3">{{ c.cards.length }}</span></h3>
                    <ul class="board-cards">
                        <li v-for="card in c.cards" :key="card.issue" class="board-card fixed">
                            <b>{{ card.issue }}</b>
                            <span class="board-name"><Link :href="address + '/runs/' + card.run">{{ card.task }}</Link><CopyId :id="card.task" /></span>
                            <p v-if="card.at || card.byReel" class="c2">{{ [card.at && moment(card.at), card.byReel && 'moved by Reel'].filter(Boolean).join(' · ') }}</p>
                            <p v-if="card.idle" class="c2">Nothing has led the card since you allowed the board, so Reel does not read it</p>
                            <p v-if="card.unread" class="c2">By {{ moment(card.unreadAt!) }} the board had not been read for a day: {{ card.unread }}</p>
                            <p v-if="goes(card)" class="c2">{{ goes(card) }}</p>
                            <p v-if="card.ask" class="board-ask"><Icon name="waiting" class="tone-wait" /><span>{{ asks(card.ask) }} <Link :href="address + '/runs/' + card.run">Answer</Link></span></p>
                        </li>
                    </ul>
                </div>
            </div>
            <p v-if="board.over" class="c3">{{ board.over === 1 ? '1 card that is finished is not shown' : board.over + ' cards that are finished are not shown' }}</p>
        </template>
    </section>
</template>
