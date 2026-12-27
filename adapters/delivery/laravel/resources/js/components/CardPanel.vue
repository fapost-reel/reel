<script setup lang="ts">
import { asks, type Card } from '../board'
import { moment } from '../format'
import Icon from './Icon.vue'

/** The card of the run's issue on the team's board: where it is, and what the person is asked about it. */
defineProps<{ card: Card; busy: boolean }>()
defineEmits<{ answer: [data: { ask: number; leave: boolean }] }>()
</script>

<!-- The names of columns are the board's: interpolated only, never markup. -->
<template>
    <section class="review" aria-label="Card">
        <h2>Card</h2>
        <p v-if="card.unread" class="banner quiet">
            <Icon name="unknown" />
            <span class="banner-text">By {{ moment(card.unreadAt!) }} the board had not been read for a day: {{ card.unread }}</span>
        </p>
        <p v-if="card.column">
            <b>{{ card.issue }}</b> {{ card.unread ? 'was' : 'is' }} in <b>{{ card.column }}</b><template v-if="card.byReel">, moved by Reel</template>
            <span v-if="card.at" class="c2"> · {{ moment(card.at) }}</span>
        </p>
        <p v-else class="c2">{{ card.issue }}: Not read yet</p>
        <p v-if="card.instead" class="c2">
            <template v-if="card.left">Reel expected it in {{ card.instead }}. You said to leave it.</template>
            <template v-else-if="card.byReel">An event led back to {{ card.instead }}. The policy of the project leaves the card where it is.</template>
            <template v-else>Reel expected it in {{ card.instead }}. Somebody else put it further, so it is left there.</template>
        </p>
        <p v-if="card.moving" class="c2">A move to {{ card.moving }} is under way.</p>
        <p v-if="card.order" class="c2">Reel moves it to {{ card.order }} once the board answers.</p>
        <template v-if="card.ask">
            <p class="waits-line"><Icon name="waiting" class="tone-wait" /><span>{{ asks(card.ask) }}</span></p>
            <div class="actions">
                <button type="button" class="btn" :disabled="busy" @click="$emit('answer', { ask: card.ask.seq, leave: false })">Move to {{ card.ask.to }}</button>
                <button type="button" class="btn" :disabled="busy" @click="$emit('answer', { ask: card.ask.seq, leave: true })">Leave it in {{ card.ask.column }}</button>
            </div>
        </template>
    </section>
</template>
