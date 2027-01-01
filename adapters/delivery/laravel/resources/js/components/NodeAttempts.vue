<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { named, ran, words } from '../format'
import { execution } from '../status'
import type { Node } from '../types'
import Status from './Status.vue'
import Sums from './Sums.vue'

defineProps<{ node: Node; project?: string }>()
</script>

<template>
    <p v-if="node.attempts.length === 0" class="c2">No attempt yet.</p>
    <ol v-else class="attempts">
        <li v-for="attempt in node.attempts" :key="attempt.id">
            <p>
                <b>Attempt {{ attempt.number }}<template v-if="attempt.number <= node.maxAttempts"> of {{ node.maxAttempts }}</template></b>
                <Status :said="execution(attempt.status)" />
            </p>
            <dl class="pairs">
                <dt>Requested</dt>
                <dd>{{ named(attempt.requested) }}</dd>
                <dt>Ran</dt>
                <dd>{{ ran(attempt) }}</dd>
            </dl>
            <p v-if="attempt.status === 'unknown'" class="tone-unknown">
                Reel does not know how the attempt ended.<template v-if="attempt.failure?.message"> {{ attempt.failure.message }}</template>
            </p>
            <p v-else-if="attempt.failure" class="tone-fail">
                {{ words(attempt.failure.kind) }}<template v-if="attempt.failure.message">: {{ attempt.failure.message }}</template>
                <!-- A model that nobody offers is chosen anew there. -->
                <Link v-if="project && attempt.failure.message.includes('page Flow')" :href="'/projects/' + project + '/flow'">Open Flow</Link>
            </p>
            <!-- What an agent wrote is untrusted data: it is only ever interpolated. -->
            <details v-if="attempt.unfinished">
                <summary>Unfinished change</summary>
                <p class="c2">The whole difference from the run's base commit as the cut left it, so after a repair it holds the earlier change too.</p>
                <p v-if="attempt.unfinished.error" class="tone-fail">{{ attempt.unfinished.error }}</p>
                <p v-else-if="!attempt.unfinished.digest" class="c2">The files differed in nothing from that commit.</p>
                <p v-else-if="attempt.unfinished.binary" class="c2">The content is not UTF-8 text.</p>
                <template v-else>
                    <pre class="patch" tabindex="0">{{ attempt.unfinished.text }}</pre>
                    <p v-if="attempt.unfinished.truncated" class="c3">Only the first 200 KB are shown.</p>
                </template>
            </details>
        </li>
    </ol>
    <Sums :sums="node.sums" />
</template>
