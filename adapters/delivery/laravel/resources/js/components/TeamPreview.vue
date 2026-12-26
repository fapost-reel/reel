<script setup lang="ts">
import { computed } from 'vue'
import { useForge } from '../forge'
import type { TeamPreview } from '../settings'
import type { Level } from '../types'
import Icon from './Icon.vue'
import TeamDiff from './TeamDiff.vue'

/** What would be sent, word for word, and how far a yes takes it. */
const props = defineProps<{ preview: TeamPreview }>()

const forge = useForge()
const goes = computed<Record<Level, string>>(() => ({
    ask: 'Reel takes it as far as the level of the project says.',
    commit: 'Reel keeps the commit in a branch of your repository and sends nothing. You merge it yourself.',
    branch: `Reel pushes a branch to ${forge.value.service} and opens no ${forge.value.request}.`,
    pull_request: `Reel opens a ${forge.value.request} and leaves it for you to merge.`,
    merge: `Reel opens a ${forge.value.request} and merges it once its checks pass, also where the repository has none: you see the whole change here.`,
}))

const ci = computed(() => props.preview.ci)
/** Why the full set may run nowhere, or "". */
const warning = computed(() => {
    const { request } = forge.value
    if (ci.value?.seen === 'none') {
        const looked = ci.value.looked === 1 ? `last ${request}` : `last ${ci.value.looked} ${request}s`
        const left = props.preview.level === 'merge' ? `, and Reel leaves the ${request} of a run open for you to merge` : ''
        return `Reel saw no check on the ${looked} into the default branch. Without CI nobody runs the full set${left}.`
    }
    if (ci.value?.seen === 'unknown') return `Reel cannot tell whether checks run on this project's ${request}s: ${ci.value.why}. Without CI nobody runs the full set.`
    return ''
})

const paths = computed(() => props.preview.paths ?? [])
const absent = computed(() => paths.value.filter((p) => p.present === false))
const tracked = computed(() => paths.value.filter((p) => p.ignored === false && p.why))
</script>

<template>
    <p>
        <template v-if="preview.created">This makes <code>.ai/config.yaml</code>:</template>
        <template v-else>This changes <code>.ai/config.yaml</code>:</template>
    </p>
    <TeamDiff :old="preview.old" :new="preview.new" />
    <p v-for="p in absent" :key="p.path" class="c2"><code>{{ p.path }}</code>: Not in this folder, nothing is copied.</p>
    <p v-for="p in tracked" :key="p.path" class="tone-fail"><code>{{ p.path }}</code>: {{ p.why }}</p>
    <p v-if="warning" class="banner" :class="ci?.seen === 'none' ? 'fails' : 'unsure'" role="alert">
        <Icon :name="ci?.seen === 'none' ? 'failed' : 'unknown'" :class="ci?.seen === 'none' ? 'tone-fail' : 'tone-unknown'" /><span class="banner-text">{{ warning }}</span>
    </p>
    <p v-else-if="ci" class="c2">Checks run on this project's {{ forge.request }}s. Whether they are the full set, Reel cannot tell.</p>
    <p>{{ goes[preview.level] }}</p>
</template>
