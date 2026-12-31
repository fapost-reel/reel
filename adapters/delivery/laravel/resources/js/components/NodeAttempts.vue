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
                <b>Attempt {{ attempt.number }} of {{ node.maxAttempts }}</b>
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
        </li>
    </ol>
    <Sums :sums="node.sums" />
</template>
