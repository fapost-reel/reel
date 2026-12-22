<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { moment, words } from '../format'
import type { Decision, Project } from '../types'

defineProps<{ project: Project; decisions: Decision[] }>()
</script>

<template>
    <section class="decisions" aria-label="Decided without you">
        <p v-if="decisions.length === 0" class="c2">The autopilot has decided nothing in this project.</p>
        <ol v-else>
            <li v-for="d in decisions" :key="d.seq">
                <h2>{{ d.question || words(d.kind) }}</h2>
                <dl class="pairs">
                    <template v-if="d.options.length">
                        <dt>Options</dt>
                        <dd>{{ d.options.join(', ') }}</dd>
                    </template>
                    <dt>Chosen</dt>
                    <dd>{{ d.choice }}</dd>
                    <template v-if="d.reason">
                        <dt>Reason</dt>
                        <dd>{{ d.reason }}</dd>
                    </template>
                </dl>
                <p class="c3">
                    <template v-if="d.run"><Link :href="'/projects/' + project.id + '/runs/' + d.run">{{ d.task }}</Link> · </template><time :datetime="d.at">{{ moment(d.at) }}</time>
                </p>
            </li>
        </ol>
    </section>
</template>
