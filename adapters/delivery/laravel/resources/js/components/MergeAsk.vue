<script setup lang="ts">
import { computed } from 'vue'
import { useForge } from '../forge'
import { lack } from '../levels'
import type { OwnChecks, Run } from '../types'
import Icon from './Icon.vue'
import NoData from './NoData.vue'

/**
 * A finished run whose checks passed: whether its pull request is merged is the person's to say. An
 * autopilot run asks for a raise of the version, and one with stops also for checks that did not run here
 * and for work that Reel did not check itself, so the question says which.
 */
const props = defineProps<{ asked: NonNullable<Run['asked']>; own?: OwnChecks | null; busy: boolean; free?: boolean }>()
// The answer names the commit that was shown, so that it fits no other.
const emit = defineEmits<{ answer: [data: { commit: string; merge: boolean }] }>()

const forge = useForge()
const missing = computed(() => lack(props.own))
const why = computed(() => {
    const { known, file } = props.asked.version
    const left = props.asked.left?.length && !missing.value ? 'Not all of them ran here. ' : ''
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
        <p><b>{{ missing ? `The checks on ${forge.service} passed, but ${missing}.` : 'The checks passed.' }} {{ why }}Merge it?</b></p>
        <p v-if="missing && !free">Reel merges by itself only what it checked itself, and a green CI does not say what it ran.</p>
        <p v-if="asked.updated">
            The branch had fallen behind, so Reel merged the default branch into it. The checks passed on this commit.
        </p>
        <template v-if="asked.conflict">
            <p>This {{ forge.request }} conflicted with the default branch, and an agent resolved it. Another agent read the result.</p>
            <p v-if="asked.kept?.length">What is left in each file, first of the default branch, then of this task:</p>
            <p v-else>What is left in each file: <NoData why="The report of the resolution cannot be read" /></p>
            <ul v-if="asked.kept?.length">
                <li v-for="(line, i) in asked.kept" :key="i">{{ line.slice(2) }}</li>
            </ul>
        </template>
        <dl class="pairs">
            <dt>{{ forge.Request }}</dt>
            <dd v-if="asked.url"><a :href="asked.url" target="_blank" rel="noopener">{{ forge.sigil }}{{ asked.number }} on {{ forge.service }}</a></dd>
            <dd v-else>Its address cannot be read.</dd>
            <template v-if="asked.version.file">
                <dt>Version</dt>
                <dd><code>{{ asked.version.file }}: {{ asked.version.old }} → {{ asked.version.new }}</code></dd>
            </template>
            <dt>Commit</dt>
            <dd><code>{{ asked.commit }}</code></dd>
            <template v-if="asked.unproven?.length">
                <dt>Not proven here</dt>
                <dd>
                    <ul>
                        <li v-for="(u, i) in asked.unproven" :key="i">{{ u.what }}. By the agent’s word it rests on <code>{{ u.left }}</code>, which could not run here</li>
                    </ul>
                </dd>
            </template>
            <template v-if="asked.left?.length">
                <dt>Left to CI</dt>
                <dd>
                    <ul>
                        <li v-for="name in asked.left" :key="name"><code>{{ name }}</code></li>
                    </ul>
                    <ul v-if="asked.proven?.length">
                        <li v-for="(p, i) in asked.proven" :key="i">{{ p.what }}: proven by the check <code>{{ p.check }}</code></li>
                    </ul>
                    A green CI does not say that it ran them. If CI does not run on macOS, nobody checked the tests that are for macOS alone.
                </dd>
            </template>
            <template v-if="asked.macOnly?.length">
                <dt>For macOS only</dt>
                <dd>
                    <ul>
                        <li v-for="line in asked.macOnly" :key="line"><code>{{ line }}</code></li>
                    </ul>
                    Not run here. Reel does not know whether CI ran them.
                </dd>
            </template>
        </dl>
        <div class="actions">
            <button type="button" class="btn primary" :disabled="busy" @click="answer(true)">Merge</button>
            <button type="button" class="btn" :disabled="busy" @click="answer(false)">Leave it open</button>
        </div>
    </section>
</template>
