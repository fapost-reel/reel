<script setup lang="ts">
import type { Artifact } from '../types'

defineProps<{ artifact: Artifact }>()
</script>

<!-- An artifact is untrusted data: its text is only ever interpolated, never used as markup. -->
<template>
    <article class="artifact">
        <h3>{{ artifact.kind }} <code :title="artifact.digest">{{ artifact.digest.slice(0, 8) }}</code></h3>
        <div v-if="artifact.error">
            <h4 class="tone-fail">{{ artifact.gone ? 'This file is gone' : 'This file no longer matches its digest' }}</h4>
            <p class="c2">{{ artifact.error }}</p>
        </div>
        <p v-else-if="artifact.binary" class="c2">The content is not UTF-8 text ({{ artifact.size }} bytes).</p>
        <template v-else>
            <pre class="artifact-text">{{ artifact.text }}</pre>
            <p v-if="artifact.truncated" class="c3">Only the first 200 KB are shown.</p>
        </template>
    </article>
</template>
