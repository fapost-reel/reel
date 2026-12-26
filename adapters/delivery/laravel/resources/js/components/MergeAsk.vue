<script setup lang="ts">
import { computed } from 'vue'
import { useForge } from '../forge'
import type { Run } from '../types'
import Icon from './Icon.vue'

/**
 * A finished run whose checks passed: whether its pull request is merged is the person's to say. An
 * autopilot run asks for a raise of the version and for checks that did not run here, so the question
 * says which.
 */
const props = defineProps<{ asked: NonNullable<Run['asked']>; busy: boolean }>()
// The answer names the commit that was shown, so that it fits no other.
const emit = defineEmits<{ answer: [data: { commit: string; merge: boolean }] }>()

const forge = useForge()
const why = computed(() => {
    const { known, file } = props.asked.version
    const left = props.asked.left?.length ? 'Not all of them ran here. ' : ''
    if (!known) return left + 'Reel cannot tell whether this raises the version. '
    return left + (file ? 'This raises the version. ' : '')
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
            <dt>{{ forge.Request }}</dt>
            <dd v-if="asked.url"><a :href="asked.url" target="_blank" rel="noopener">#{{ asked.number }} on {{ forge.service }}</a></dd>
            <dd v-else>Its address cannot be read.</dd>
            <template v-if="asked.version.file">
                <dt>Version</dt>
                <dd><code>{{ asked.version.file }}: {{ asked.version.old }} → {{ asked.version.new }}</code></dd>
            </template>
            <dt>Commit</dt>
            <dd><code>{{ asked.commit }}</code></dd>
            <template v-if="asked.left?.length">
                <dt>Left to CI</dt>
                <dd>
                    <ul>
                        <li v-for="name in asked.left" :key="name"><code>{{ name }}</code></li>
                    </ul>
                    A green CI does not say that it ran them. If CI does not run on macOS, nobody checked the tests that are for macOS alone.
                </dd>
            </template>
        </dl>
        <div class="actions">
            <button type="button" class="btn primary" :disabled="busy" @click="answer(true)">Merge</button>
            <button type="button" class="btn" :disabled="busy" @click="answer(false)">Leave it open</button>
        </div>
    </section>
</template>
