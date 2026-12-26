<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { computed } from 'vue'
import { useAction } from '../actions'
import AppLayout from '../components/AppLayout.vue'
import Icon from '../components/Icon.vue'
import MergeAsk from '../components/MergeAsk.vue'
import QuestionCard from '../components/QuestionCard.vue'
import SendPreview from '../components/SendPreview.vue'
import { moment, words } from '../format'
import { action, ended, proposed } from '../proposal'
import { frameProps, useLive } from '../socket'
import type { Frame, Proposal, WaitingItem, WaitingList } from '../types'

const props = defineProps<Frame & { list: WaitingList }>()

const connection = useLive({
    project: props.project.id,
    run: () => '',
    request: () => ({ only: [...frameProps, 'list'] }),
})

const at = computed(() => '/projects/' + props.project.id)
const run = (id: string) => at.value + '/runs/' + id
const { busy, refusal, post } = useAction()

const take = (p: Proposal, data: Record<string, unknown> = {}) => post(at.value + '/proposals/' + p.id + '/take', data)
const dismiss = (p: Proposal) => post(at.value + '/proposals/' + p.id + '/decline', {})

/** The proposal that answers what the item asks; any other stands under it with a button of its own. */
const kinds: Partial<Record<WaitingItem['kind'], Proposal['kind']>> = { question: 'answer', send: 'send', merge: 'merge' }
const own = (item: WaitingItem) => item.proposals.find((p) => p.kind === kinds[item.kind])
const others = (item: WaitingItem) => item.proposals.filter((p) => p !== own(item))
// By what waits, not by its proposals: one that arrives leaves what the person is typing.
const key = (item: WaitingItem) => [item.kind, item.run, item.node, item.stop, item.run ? '' : item.proposals[0]?.id].join()

function answer(item: WaitingItem, answers: { id: string; choice: string }[]) {
    const draft = own(item)
    if (draft) take(draft, { answers })
    else post(run(item.run) + '/answer', { node: item.node, stop: item.stop, answers })
}

function send(item: WaitingItem, digest: string) {
    const draft = own(item)
    if (draft) take(draft, { digest })
    else post(run(item.run) + '/send', { node: item.node, stop: item.stop, digest })
}

function merge(item: WaitingItem, data: { commit: string; merge: boolean }) {
    const draft = own(item)
    // A yes takes the agent's proposal; to leave it open is the person's own word.
    if (draft && data.merge) take(draft)
    else post(run(item.run) + '/merge', data)
}
</script>

<!-- What an agent wrote is interpolated only, never markup. -->
<template>
    <AppLayout :frame="$props" :connection="connection" section="waiting">
        <template #title><h1>Waiting for you</h1></template>
        <div class="waiting">
            <p v-if="refusal" class="banner fails waiting-refusal" role="alert">
                <Icon name="failed" class="tone-fail" /><span class="banner-text">{{ refusal }}</span>
            </p>
            <div v-if="!list.important.length && !list.rest.length && !list.outdated.length" class="empty">
                <h2>Nothing waits for you.</h2>
            </div>

            <section v-if="list.important.length" aria-labelledby="w-gates">
                <h2 id="w-gates" class="queue-head">Designs to approve</h2>
                <ul>
                    <li v-for="item in list.important" :key="key(item)" class="waits">
                        <p class="waits-line">
                            <Icon name="waiting" class="tone-wait" /><b>{{ item.task }}</b>
                            <span v-if="item.stage" class="c2">{{ item.stage }}</span>
                            <Link class="btn" :href="run(item.run)">Read the design</Link>
                        </p>
                        <!-- A run at its gate may still be proposed for cancelling; nothing here approves. -->
                    <div v-for="p in others(item)" :id="'proposal-' + p.id" :key="p.id" class="proposal">
                        <p class="c2">Proposed by an agent ({{ p.client }}), {{ moment(p.madeAt) }}.</p>
                        <p>{{ p.reason }}</p>
                        <div class="actions">
                            <button type="button" class="btn" :class="{ danger: p.kind === 'cancel_run' }" :disabled="busy" @click="take(p)">{{ action(p) }}</button>
                            <button type="button" class="btn ghost" :disabled="busy" @click="dismiss(p)">Dismiss</button>
                        </div>
                    </div>
                    </li>
                </ul>
            </section>

            <ul v-if="list.rest.length" aria-label="Everything else">
                <li v-for="item in list.rest" :key="key(item)" class="waits">
                    <template v-if="item.kind !== 'proposal'">
                        <p class="waits-line">
                            <Icon name="waiting" class="tone-wait" /><b>{{ item.task }}</b>
                            <span class="c2">{{ item.kind === 'merge' ? 'merge' : words(item.need) }}{{ item.stage ? ' · ' + item.stage : '' }}</span>
                            <Link :href="run(item.run)">Open the run</Link>
                        </p>
                        <p v-if="item.reason" class="c2">{{ item.reason }}</p>
                    </template>

                    <template v-if="item.kind === 'question'">
                        <p v-if="item.unreadable" class="tone-fail">{{ item.unreadable }}</p>
                        <template v-if="own(item)">
                            <p :id="'proposal-' + own(item)!.id" class="c2">
                                Draft by an agent ({{ own(item)!.client }}), {{ moment(own(item)!.madeAt) }}. Edit it before you send.
                            </p>
                            <p>{{ own(item)!.reason }}</p>
                        </template>
                        <QuestionCard
                            v-if="item.questions.length" :questions="item.questions" :draft="own(item)?.answers ?? null"
                            :stop="item.stop" :busy="busy" @answer="answer(item, $event)"
                        >
                            <button v-if="own(item)" type="button" class="btn" :disabled="busy" @click="dismiss(own(item)!)">Dismiss draft</button>
                        </QuestionCard>
                    </template>

                    <template v-if="item.kind === 'send' || item.kind === 'merge'">
                        <div v-if="own(item)" :id="'proposal-' + own(item)!.id" class="proposal">
                            <p class="c2">Proposed by an agent ({{ own(item)!.client }}), {{ moment(own(item)!.madeAt) }}.</p>
                            <p>{{ own(item)!.reason }}</p>
                            <button type="button" class="btn" :disabled="busy" @click="dismiss(own(item)!)">Dismiss</button>
                        </div>
                        <SendPreview
                            v-if="item.kind === 'send'" :address="run(item.run)" :busy="busy"
                            @send="send(item, $event)" @cancel="post(run(item.run) + '/cancel', { ...$event, node: item.node, stop: item.stop })"
                        />
                        <MergeAsk v-else-if="item.asked" :asked="item.asked" :busy="busy" @answer="merge(item, $event)" />
                    </template>

                    <div v-for="p in others(item)" :id="'proposal-' + p.id" :key="p.id" class="proposal">
                        <p class="c2">Proposed by an agent ({{ p.client }}), {{ moment(p.madeAt) }}.</p>
                        <p>{{ p.reason }}</p>
                        <div class="actions">
                            <button type="button" class="btn" :class="{ danger: p.kind === 'cancel_run' }" :disabled="busy" @click="take(p)">{{ action(p) }}</button>
                            <button type="button" class="btn ghost" :disabled="busy" @click="dismiss(p)">Dismiss</button>
                        </div>
                    </div>
                </li>
            </ul>

            <section v-if="list.outdated.length" aria-labelledby="w-outdated">
                <h2 id="w-outdated" class="queue-head">Outdated</h2>
                <ul>
                    <li v-for="p in list.outdated" :id="'proposal-' + p.id" :key="p.id" class="waits">
                        <p><b>{{ proposed(p) }}</b> <span class="c2">proposed by an agent ({{ p.client }})</span></p>
                        <p>{{ p.reason }}</p>
                        <p class="c2">{{ p.why }}</p>
                        <div class="actions"><button type="button" class="btn" :disabled="busy" @click="dismiss(p)">Dismiss</button></div>
                    </li>
                </ul>
            </section>

            <section v-if="list.decided.length" aria-labelledby="w-decided">
                <h2 id="w-decided" class="queue-head">Decided lately</h2>
                <ul>
                    <li v-for="p in list.decided" :id="'proposal-' + p.id" :key="p.id" class="waits">
                        <p><b>{{ proposed(p) }}</b> <span class="c2">proposed by an agent ({{ p.client }})</span></p>
                        <p class="c2">{{ ended(p) }}<template v-if="p.settledAt"> · {{ moment(p.settledAt) }}</template></p>
                    </li>
                </ul>
            </section>
        </div>
    </AppLayout>
</template>
