<script setup lang="ts">
import { computed } from 'vue'
import { useForge } from '../forge'
import { duration, moment } from '../format'
import type { Review, Reviewer, ReviewRound, ReviewWait } from '../types'
import Icon from './Icon.vue'
import NoData from './NoData.vue'

/** The review of the pull request outside Reel: a row for each round of each reviewer. */
const props = defineProps<{ review: Review; clock: number }>()
const forge = useForge()

// What nobody reads any more does not go on counting.
const now = computed(() => (props.review.unreadAt ? Date.parse(props.review.unreadAt) : props.clock))
const count = computed(() => props.review.rounds + (props.review.rounds === 1 ? ' round' : ' rounds'))

const states: Record<Reviewer['state'], string> = { new: 'new', follow_up: 'follow-up', author: 'waiting for the author', done: 'done', '': '' }
const verdicts: Record<string, string> = { approved: 'approved', changes_requested: 'asked for changes', commented: 'commented', dismissed: 'dismissed since' }

function name({ name, kind }: Reviewer) {
    if (!name) return (kind === 'team' ? 'a team ' : 'an account ') + forge.value.Service + ' does not name'
    return kind === 'person' ? name : name + ' ' + kind
}
const said = (round: ReviewRound) => (round.reviewed ? (verdicts[round.verdict] ?? 'reviewed') : 'not yet')
const lasted = (wait: ReviewWait) =>
    duration(Math.max(0, (wait.to ? Date.parse(wait.to) : now.value) - Date.parse(wait.from!))) + (wait.to || props.review.unreadAt ? '' : ' so far')
const why = (wait: ReviewWait) => ({
    not_asked: 'Nobody asked them by name before they reviewed',
    untold: forge.value.Service + ' did not let Reel read when it began or ended',
    overlapped: 'The next change was pushed before this round was over',
    '': undefined,
})[wait.why]
</script>

<template>
    <section class="review" aria-label="Review">
        <h2>Review<template v-if="review.rounds">: {{ count }}</template></h2>
        <p v-if="review.unread" class="banner quiet">
            <Icon name="unknown" />
            <span class="banner-text"><template v-if="review.read">{{ forge.Service }} has not been read since {{ moment(review.unreadAt!) }}: </template>{{ review.unread }}</span>
        </p>
        <p v-if="review.error" class="c2">{{ review.error }}</p>
        <p v-else-if="!review.read && !review.unread" class="c2">Not read yet</p>
        <p v-else-if="review.read && !review.reviewers.length" class="c2">Nobody was asked and nobody has reviewed</p>
        <div v-else-if="review.reviewers.length" class="review-scroll" tabindex="0" role="region" aria-label="Rounds of the review">
            <table>
                <thead>
                    <tr>
                        <th scope="col">Reviewer</th>
                        <th scope="col">State</th>
                        <th scope="col" class="num">Round</th>
                        <th scope="col">Said</th>
                        <th scope="col" class="num">Wait for the review</th>
                        <th scope="col" class="num">Wait for the fixes</th>
                    </tr>
                </thead>
                <tbody v-for="(reviewer, i) in review.reviewers" :key="i">
                    <tr v-for="(round, n) in reviewer.rounds" :key="n">
                        <template v-if="n === 0">
                            <th scope="rowgroup" :rowspan="reviewer.rounds.length">{{ name(reviewer) }}</th>
                            <td class="review-state" :rowspan="reviewer.rounds.length">
                                <template v-if="reviewer.state">{{ states[reviewer.state] }}</template>
                                <NoData v-else :why="forge.Service + ' did not let Reel read whether anything was pushed since'" />
                            </td>
                        </template>
                        <td class="round-cell num">{{ n + 1 }}</td>
                        <td class="round-cell">{{ said(round) }}</td>
                        <td v-for="(wait, w) in [round.review, round.fixes]" :key="w" class="round-cell num">
                            <template v-if="!wait">none</template>
                            <NoData v-else-if="wait.why" :why="why(wait)" />
                            <template v-else>{{ lasted(wait) }}</template>
                        </td>
                    </tr>
                </tbody>
            </table>
        </div>
    </section>
</template>
