<script setup lang="ts">
import { computed } from 'vue'
import { useForge } from '../forge'
import { age, moment } from '../format'
import { link } from '../knowledge'
import type { ReviewRequest, Reviews } from '../types'
import Icon from './Icon.vue'
import NoData from './NoData.vue'

/** The pull requests of others that the person was asked to review, by whose turn it is. */
const props = defineProps<{ requests: Reviews['requests']; held: boolean; clock: number }>()
const forge = useForge()

const groups = computed(() => {
    const of = (...states: ReviewRequest['state'][]) => props.requests.items.filter((r) => states.includes(r.state))
    return [
        { key: 'ask', name: 'To review', items: of('new', 'follow_up') },
        { key: 'author', name: 'With the author', items: of('author') },
        { key: 'unknown', name: 'Not known', items: of('') },
        { key: 'done', name: 'Done', items: of('done') },
    ].filter((g) => g.items.length)
})
/** Said only where Reel knows it: a request may come by either source. */
const nobody = computed(() => props.requests.read && !props.held && !props.requests.silent.length && !groups.value.some((g) => g.key !== 'done'))
const source = (name: string) => (name === 'forge' ? forge.value.Service : "The team's channel")
const title = (r: ReviewRequest) => (forge.value.sigil + r.number + ' ' + r.title).trim()
</script>

<!-- What others wrote is interpolated only, never markup. -->
<template>
    <section aria-label="Reviews asked of you">
        <h2>Reviews asked of you</h2>
        <p v-for="s in requests.silent" :key="s.source" class="banner quiet">
            <Icon name="unknown" />
            <span class="banner-text">{{ source(s.source) }} has not been read {{ s.read ? 'since ' + moment(s.since) : 'yet' }}: {{ s.why }}</span>
        </p>
        <p v-if="!requests.read && !requests.silent.some((s) => s.source === 'forge')" class="c2">Not read yet</p>
        <p v-if="nobody" class="c2">Nobody waits for your review</p>
        <component :is="g.key === 'done' ? 'details' : 'div'" v-for="g in groups" :key="g.key" :data-group="g.key" class="sought">
            <component :is="g.key === 'done' ? 'summary' : 'h3'"><Icon v-if="g.key === 'ask'" name="waiting" class="tone-wait" />{{ g.name }} <span class="c3">{{ g.key === 'done' ? requests.done : g.items.length }}</span></component>
            <ul>
                <li v-for="r in g.items" :key="r.url" class="sought-row">
                    <span class="sought-what">
                        <a v-if="link(r.url)" :href="link(r.url)" target="_blank" rel="noopener">{{ title(r) }}</a>
                        <template v-else>{{ title(r) }}</template>
                    </span>
                    <span class="sought-who c2">{{ r.author }}<template v-if="r.state === 'follow_up'"> · follow-up</template><template v-if="r.named"> · from the channel</template></span>
                    <span v-if="r.state !== 'done'" class="sought-since" :class="{ 'tone-wait': g.key === 'ask' }">
                        <span v-if="r.since" :title="'Since ' + moment(r.since)">{{ age(r.since, clock) }}</span>
                        <NoData v-else :why="r.unread || forge.Service + ' did not say since when'" />
                    </span>
                </li>
            </ul>
            <p v-if="g.key === 'done' && requests.done > g.items.length" class="c3">The last {{ g.items.length }} are shown</p>
        </component>
    </section>
</template>
