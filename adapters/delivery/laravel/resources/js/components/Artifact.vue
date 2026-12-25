<script setup lang="ts">
import { useForge } from '../forge'
import type { Artifact } from '../types'

defineProps<{ artifact: Artifact }>()
const forge = useForge()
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
            <dd v-if="artifact.pull.number"><a :href="artifact.pull.url" target="_blank" rel="noopener">#{{ artifact.pull.number }} on {{ forge.service }}</a></dd>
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
        <template v-else>
            <pre class="artifact-text">{{ artifact.text }}</pre>
            <p v-if="artifact.truncated" class="c3">Only the first 200 KB are shown.</p>
        </template>
    </article>
</template>
