<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { heading, type Channel, type ChannelAnswer } from '../channel'
import { moment } from '../format'
import Icon from './Icon.vue'

/** What Reel says to the team in its channel, each message after the person's yes. */
const props = defineProps<{ channel: Channel; busy: boolean }>()
const emit = defineEmits<{ answer: [data: ChannelAnswer] }>()

const ask = computed(() => props.channel.ask)
// What the person typed stays while the page is refreshed, and goes with its question.
const text = ref(ask.value?.text ?? '')
watch(() => ask.value?.seq, () => (text.value = ask.value?.text ?? ''))
const answer = (what: ChannelAnswer['do']) => emit('answer', { ask: ask.value!.seq, do: what, text: what === 'send' ? text.value : '' })
// What the team did under the request. Where nobody read the thread, that is said and not that nobody answered. Of one
// that ended an earlier Reel may have read it and kept no record.
const under = computed(() => {
    const { over, read, replies, more, lastReply, reactions } = props.channel
    const parts = [reactions.map((r) => `:${r.name}: ${r.count}`).join('  ')]
    if (replies) parts.push(replies + (more ? '+' : '') + (replies === 1 && !more ? ' reply' : ' replies') + (lastReply ? ', the last at ' + moment(lastReply) : ''))
    return parts.filter(Boolean).join(' · ') || (over ? 'No reply or reaction is known' : read ? 'No reply or reaction yet' : 'Not read yet')
})
</script>

<!-- The names of the channel and of people are Slack's: interpolated only, never markup. -->
<template>
    <section class="review" aria-label="Team channel">
        <h2>Team channel</h2>
        <p v-if="channel.unread" class="banner quiet">
            <Icon name="unknown" />
            <span class="banner-text">{{ moment(channel.unreadAt!) }}: {{ channel.unread }}</span>
        </p>
        <template v-for="m in channel.sent" :key="m.seq">
            <p>
                <b>{{ heading(m) }}</b><span class="c2"> · sent {{ moment(m.at) }}</span>
                <template v-if="m.link">{{ ' ' }}<a :href="m.link" target="_blank" rel="noreferrer">Open it in Slack</a></template>
            </p>
            <p class="c2 said">{{ m.text }}</p>
            <!-- One that arrived by the person's word alone has no address, and Reel cannot read under it. -->
            <p v-if="m.moment === 'opened' && m.link" class="c2">{{ under }}</p>
        </template>
        <template v-if="ask">
            <p class="waits-line">
                <Icon v-if="ask.state === 'unknown'" name="unknown" class="tone-unknown" />
                <Icon v-else-if="ask.state !== 'sending'" name="waiting" class="tone-wait" />
                <b>{{ heading(ask) }}</b>
                <a :href="ask.place" target="_blank" rel="noreferrer">Open the channel</a>
            </p>
            <p v-if="ask.shared" class="review-note"><Icon name="unknown" /><span>People of another company read this channel.</span></p>
            <p v-if="ask.private" class="c2">The channel is private.</p>
            <template v-if="ask.state === 'unknown'">
                <p class="c2 said">{{ ask.text }}</p>
                <p>{{ ask.looked ? 'Slack did not confirm it. Reel looked in the channel and did not find it, but it may be there.' : 'Slack did not confirm it. Reel looks for it in the channel.' }}</p>
                <div class="actions">
                    <button type="button" class="btn" :disabled="busy" @click="answer('arrived')">It arrived</button>
                    <button type="button" class="btn" :disabled="busy" @click="answer('lost')">It did not arrive</button>
                </div>
            </template>
            <template v-else>
                <p v-if="ask.state === 'failed'" class="review-note tone-fail" role="alert"><Icon name="failed" /><span>Not sent: {{ ask.why }}</span></p>
                <textarea v-model="text" class="field" rows="4" maxlength="3000" aria-label="What the team reads" :disabled="busy || ask.state === 'sending'"></textarea>
                <p v-if="ask.state === 'sending'" class="c2" role="status">It is being sent.</p>
                <div class="actions">
                    <button type="button" class="btn primary" :disabled="busy || ask.state === 'sending' || text.trim() === ''" @click="answer('send')">Send</button>
                    <button type="button" class="btn" :disabled="busy || ask.state === 'sending'" @click="answer('skip')">Skip</button>
                </div>
            </template>
        </template>
    </section>
</template>
