<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ask } from '../actions'
import { useForge } from '../forge'
import { day, minutes } from '../format'
import type { Changes } from '../types'
import FileNames from './FileNames.vue'

/** What changed around a paused run, since its pause began. */
// stop names the pause: an answer of another one is not shown. The slot holds the buttons of the pause,
// which wait for nothing here.
const props = defineProps<{ address: string; stop: number }>()

const shown = ref<Changes>()
const failed = ref('')
const loading = ref(false)
const forge = useForge()
let asked = 0

// Reel asks the sandbox, git and the forge for it, so it is a request of its own. An answer is not
// kept while another is asked: what it said may be no longer so.
async function load() {
    const mine = ++asked
    loading.value = true
    failed.value = ''
    shown.value = undefined
    try {
        const got = await ask<Changes>(props.address + '/changes')
        if (mine !== asked) return
        if (got.error) failed.value = got.error
        else if (got.stop === props.stop) shown.value = got
        else failed.value = 'The run has moved on since this was asked. Ask again.'
    } catch {
        if (mine !== asked) return
        failed.value = 'What changed could not be read. Check that Reel runs, then ask again.'
    }
    loading.value = false
}
// A look under way answers for the focus too: nothing it found is shown yet.
const again = () => {
    if (!loading.value) load()
}
watch(() => [props.address, props.stop], load)
onMounted(() => {
    load()
    window.addEventListener('focus', again)
})
onBeforeUnmount(() => window.removeEventListener('focus', again))

const main = computed(() => shown.value!.main)
// Said of a copy that the forge did not confirm just now.
const stale = computed(() => main.value.state !== 'known' && main.value.commits !== null)
const asOf = computed(() => {
    const at = main.value.asOf
    return at ? 'As of ' + day(at) + ' ' + minutes(Date.parse(at)) : 'As Reel last saw it'
})
// The documents are compared also where no commits could be counted.
const when = computed(() => (main.value.state === 'known' ? 'now' : stale.value ? 'as of the same time' : 'as Reel last saw it'))
const commits = computed(() => main.value.commits + (main.value.commits === 1 ? ' commit' : ' commits') + ' this run does not have.')
const silence = computed(() => (main.value.state === 'unasked' ? 'Reel could not ask ' : '') + forge.value.service + (main.value.state === 'unasked' ? '.' : ' did not answer.'))
const unknown = computed(() => {
    const service = forge.value.service
    return {
        known: 'Not known.',
        silent: 'Not known: ' + service + ' did not answer.',
        unasked: 'Not known: Reel could not ask ' + service + '. Check the account of this project in its settings.',
        level: 'Not known: at the level Commit Reel does not ask ' + service + '.',
        no_origin: 'Not known: origin names no repository of a forge.',
        fetching: 'Reel is still fetching main. Ask again in a moment.',
        unknown: 'Not known.',
    }[main.value.state]
})

const knowledge = computed(() => shown.value!.knowledge.names.map((name) => name.replace(/^\.ai\/knowledge\//, '')))

/** Said only when every part is known and empty. */
const nothing = computed(() => {
    const s = shown.value
    return (
        !!s &&
        s.main.state === 'known' &&
        s.main.commits === 0 &&
        (s.same.state === 'none' || (s.same.state === 'known' && !s.same.names.length)) &&
        s.knowledge.state === 'known' &&
        !s.knowledge.names.length &&
        s.files.state === 'same'
    )
})

/** The forge may answer on a second asking, or the files be read. */
const asAgain = computed(() => {
    if (failed.value) return true
    const s = shown.value
    return !!s && (['silent', 'unasked', 'fetching'].includes(s.main.state) || s.files.state === 'unknown')
})
const without = computed(() => !!shown.value && ['silent', 'unasked', 'fetching'].includes(shown.value.main.state))
</script>

<template>
    <p v-if="loading" class="c2" role="status">Looking at what changed since then. This takes a few seconds.</p>
    <p v-if="failed" class="tone-fail" role="alert">{{ failed }}</p>
    <p v-if="nothing" class="c2">Nothing changed since then: not on main, in the knowledge or in the files of this run.</p>
    <template v-else-if="shown">
        <h3>Since then</h3>
        <dl class="pairs">
            <dt>Main</dt>
            <dd>
                <template v-if="main.commits === null">{{ unknown }}</template>
                <template v-else-if="stale">{{ silence }} {{ asOf }}: {{ commits }}</template>
                <template v-else>{{ commits }}</template>
            </dd>
            <template v-if="shown.same.state !== 'none'">
                <dt>Same files</dt>
                <dd>
                    <template v-if="shown.same.state === 'unknown'">Not known.</template>
                    <template v-else-if="!shown.same.names.length">None{{ stale ? ', as of the same time' : '' }}.</template>
                    <template v-else>Changed in this run and on main{{ stale ? ', as of the same time' : '' }}: <FileNames :names="shown.same.names" />. The merge may conflict.</template>
                </dd>
            </template>
            <template v-if="shown.knowledge.state === 'unknown' || knowledge.length">
                <dt>Knowledge</dt>
                <dd>
                    <template v-if="shown.knowledge.state === 'unknown'">Not known.</template>
                    <template v-else>Different on main {{ when }}: <FileNames :names="knowledge" />. This run goes on with the text it began with.</template>
                </dd>
            </template>
            <dt>Files of the run</dt>
            <dd>
                <template v-if="shown.files.state === 'same'">Not changed.</template>
                <template v-else-if="shown.files.state === 'unkept'">Not known: Reel did not note them when the pause began.</template>
                <template v-else-if="shown.files.state === 'unknown'">Not known: Reel could not read them.</template>
                <template v-else-if="!shown.files.names.length">You or another program changed files during the pause.</template>
                <template v-else>You or another program changed <FileNames :names="shown.files.names" /> during the pause.</template>
            </dd>
        </dl>
    </template>
    <p v-if="without" class="c2">You can resume without waiting for this.</p>
    <div class="actions stay">
        <slot />
        <button v-if="asAgain" type="button" class="btn ghost" @click="load()">Ask again</button>
    </div>
</template>
