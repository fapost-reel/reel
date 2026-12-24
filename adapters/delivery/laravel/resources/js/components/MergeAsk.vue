<script setup lang="ts">
import { computed } from 'vue'
import type { Run } from '../types'
import Icon from './Icon.vue'

/**
 * A finished run whose checks passed: whether its pull request is merged is the person's to say. An
 * autopilot run asks for a raise of the version alone, so the question says that it is one.
 */
const props = defineProps<{ asked: NonNullable<Run['asked']>; busy: boolean }>()
// The answer names the commit that was shown, so that it fits no other.
const emit = defineEmits<{ answer: [data: { commit: string; merge: boolean }] }>()

const why = computed(() => {
    const { known, file } = props.asked.version
    if (!known) return 'Reel cannot tell whether this raises the version. '
    return file ? 'This raises the version. ' : ''
})

function answer(merge: boolean) {
    if (!props.busy) emit('answer', { commit: props.asked.commit, merge })
}
</script>

<template>
    <section class="dock" aria-label="Waiting for you">
        <p class="dock-kicker tone-wait"><Icon name="waiting" />Waiting for you</p>
        <p><b>The checks passed. {{ why }}Merge it?</b></p>
        <p v-if="asked.updated">
            The branch had fallen behind, so Reel merged the default branch into it. The checks passed on this commit.
        </p>
        <dl class="pairs">
            <dt>Pull request</dt>
            <dd v-if="asked.url"><a :href="asked.url" target="_blank" rel="noopener">#{{ asked.number }} on GitHub</a></dd>
            <dd v-else>Its address cannot be read.</dd>
            <template v-if="asked.version.file">
                <dt>Version</dt>
                <dd><code>{{ asked.version.file }}: {{ asked.version.old }} → {{ asked.version.new }}</code></dd>
            </template>
            <dt>Commit</dt>
            <dd><code>{{ asked.commit }}</code></dd>
        </dl>
        <div class="actions">
            <button type="button" class="btn primary" :disabled="busy" @click="answer(true)">Merge</button>
            <button type="button" class="btn" :disabled="busy" @click="answer(false)">Leave it open</button>
        </div>
    </section>
</template>
