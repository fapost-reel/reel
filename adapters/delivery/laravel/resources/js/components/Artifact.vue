<script setup lang="ts">
import { computed } from 'vue'
import { answersIn, questionsIn } from '../asked'
import { useForge } from '../forge'
import type { Artifact } from '../types'

const props = defineProps<{ artifact: Artifact }>()
const forge = useForge()
// The two that are kept as JSON are read out; one that cannot be read is shown as it is.
const questions = computed(() => (props.artifact.kind === 'questions' ? questionsIn(props.artifact.text) : null))
const answers = computed(() => (props.artifact.kind === 'answers' ? answersIn(props.artifact.text) : null))
</script>

<!-- An artifact is untrusted data: its text is only ever interpolated, never used as markup. -->
<template>
    <article class="artifact">
        <h3>{{ forge.kind(artifact.kind) }} <code :title="artifact.digest">{{ artifact.digest.slice(0, 8) }}</code></h3>
        <div v-if="artifact.error">
            <h4 class="tone-fail">{{ artifact.gone ? 'This file is gone' : 'This file no longer matches its digest' }}</h4>
            <p class="c2">{{ artifact.error }}</p>
        </div>
        <p v-else-if="artifact.binary" class="c2">The content is not UTF-8 text ({{ artifact.size }} bytes).</p>
        <dl v-else-if="artifact.pull" class="pairs">
            <dt>{{ forge.Request }}</dt>
            <dd v-if="artifact.pull.number"><a :href="artifact.pull.url" target="_blank" rel="noopener">{{ forge.sigil }}{{ artifact.pull.number }} on {{ forge.service }}</a></dd>
            <dd v-else-if="artifact.pull.local">Nothing was sent. The branch is in the project's repository.</dd>
            <dd v-else>No {{ forge.request }} was opened. The branch is on {{ forge.service }}.</dd>
            <dt>Branch</dt>
            <dd><code>{{ artifact.pull.branch }}</code></dd>
            <dt>Commit</dt>
            <dd><code>{{ artifact.pull.commit }}</code></dd>
            <template v-if="artifact.pull.leftOut.length">
                <dt>Not sent</dt>
                <dd>{{ artifact.pull.leftOut.join(', ') }}</dd>
            </template>
        </dl>
        <template v-else-if="questions">
            <p class="c2">The stage could not decide {{ questions.length === 1 ? 'this' : 'these' }} alone, so it asked and stopped.</p>
            <section v-for="q in questions" :key="q.id" class="asked">
                <h4>{{ q.text }}</h4>
                <ul>
                    <li v-for="(option, i) in q.options" :key="i" :class="{ recommended: option === q.recommended }">
                        {{ option }} <span v-if="option === q.recommended" class="tag">recommended</span>
                    </li>
                </ul>
                <p v-if="q.reason" class="c2">Why: {{ q.reason }}</p>
            </section>
        </template>
        <template v-else-if="answers">
            <p class="c2">What the stage was answered.</p>
            <dl class="pairs">
                <template v-for="a in answers" :key="a.id">
                    <dt>{{ a.id }}</dt>
                    <dd><b>{{ a.choice }}</b><p v-if="a.reason" class="c2">Why: {{ a.reason }}</p></dd>
                </template>
            </dl>
        </template>
        <template v-else>
            <pre class="artifact-text">{{ artifact.text }}</pre>
            <p v-if="artifact.truncated" class="c3">Only the first 200 KB are shown.</p>
        </template>
    </article>
</template>
