<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { ask } from '../actions'
import { useForge } from '../forge'
import type { Held, Outcome } from '../types'
import CancelAsk from './CancelAsk.vue'

/** What is known of an attempt nobody knows the end of, and the ways on. */
// cancelled: the run was asked to be cancelled, and Reel refuses a repeat of such a run.
const props = defineProps<{ address: string; busy: boolean; cancelled: boolean; stillRuns?: boolean }>()
defineEmits<{ repeat: []; cancel: [data: Record<string, unknown>] }>()

const shown = ref<Outcome>()
const failed = ref('')
const loading = ref(false)
const forge = useForge()

// Reel asks the sandbox, git and the forge for it, so it is a request of its own. The buttons do not wait.
async function load(keep = false) {
    if (loading.value) return
    loading.value = true
    failed.value = ''
    if (!keep) shown.value = undefined
    try {
        const got = await ask<Outcome>(props.address + '/outcome')
        if (got.error) failed.value = got.error
        else shown.value = got
        if (got.error) shown.value = undefined
    } catch {
        shown.value = undefined
        failed.value = 'What is known could not be read. Check that Reel runs, then ask again.'
    }
    loading.value = false
}
// The files and the forge move on with no event of Reel's, so whoever comes back to the page is told anew.
const again = () => load(true)
onMounted(() => {
    load()
    window.addEventListener('focus', again)
})
onBeforeUnmount(() => window.removeEventListener('focus', again))

const processes = {
    ended: 'Ended. Reel checked.',
    may_run: 'May still be running. Nothing new was started in the same files.',
    unknown: 'Not known.',
}
const files = {
    same: 'As the stage found them.',
    different: 'Different from how the stage found them.',
    busy: 'Not known while the process may be running.',
    unknown: 'Not known.',
}

const sent = computed(() => shown.value?.sent)
const silent = computed(() => 'Not known: ' + forge.value.service + ' did not answer.')
const unasked = computed(() => 'Not known: Reel could not ask ' + forge.value.service + '. Check the account of this project in its settings.')
const noForge = 'Not known: origin names no repository of a forge.'

/** What stands after the name of the branch, for the forge and for the person's repository. */
const whose = ' Whether it holds the work of this run is not known.'
const there = (held: Held) => ({
    ours: ' is on ' + forge.value.service + '.',
    other: ' is on ' + forge.value.service + ' and holds other work than this run made.',
    there: ' is on ' + forge.value.service + '.' + whose,
})[held as 'ours' | 'other' | 'there']
const here: Partial<Record<Held, string>> = {
    ours: ' holds the work of this run.',
    other: ' holds other work than this run made.',
    there: ' is there.' + whose,
}
const off = (held: Held) => ({
    ours: ' is in your repository, not on ' + forge.value.service + '.',
    other: ' in your repository holds other work than this run made. It is not on ' + forge.value.service + '.',
    there: ' is in your repository, not on ' + forge.value.service + '.' + whose,
    none: ' is not on ' + forge.value.service + ' or in your repository.',
    unknown: ' is not on ' + forge.value.service + '. Whether it is in your repository is not known.',
    no_forge: '',
    unasked: '',
})[held]

/** Why nothing is known of the forge's side. */
const unsaid = (state: string) => (state === 'no_forge' ? noForge : state === 'unasked' ? unasked.value : silent.value)

const pulls = { open: 'open', merged: 'merged', closed: 'closed' } as const
const stands = computed(() => (sent.value && sent.value.pull in pulls ? pulls[sent.value.pull as keyof typeof pulls] : ''))

/** Nothing of it is out there. A push that outlived Reel may still bring it. */
const unsent = computed(() => sent.value?.remote === 'none' && sent.value.pull === 'none')

const asAgain = computed(() => {
    const s = shown.value
    return !!failed.value || unsent.value || s?.files === 'unknown' || s?.process === 'unknown' || ['unknown', 'unasked'].some((state) => s?.sent?.remote === state || s?.sent?.pull === state)
})

/** What a repeat would do, where that is sure. */
const hint = computed(() => {
    if (props.cancelled || !shown.value) return ''
    const s = sent.value
    if (!s) {
        if (shown.value.process === 'ended') return 'Repeat goes on from the files as they are.'
        return shown.value.process === 'may_run' ? 'Reel tries to stop it again when you press Repeat. If this comes back, restart your Mac.' : ''
    }
    if (s.remote === 'ours' && s.pull === 'open') return 'Repeat is safe: it uses this branch and this ' + forge.value.request + ' and opens no second one.'
    if (s.remote === 'other' || s.local === 'other') return 'Repeat never overwrites that branch.'
    if (s.remote === 'ours' && s.pull === 'none') return 'Repeat is safe: it uses this branch and sends only what is missing.'
    if (unsent.value) return 'If Reel was cut off, a git push may still be going on for about two minutes. Then press Ask again, and if the branch is still missing, press Repeat.'
    if (s.remote === 'unknown' || s.remote === 'unasked')
        return 'Look on ' + forge.value.service + ' for the branch and its ' + forge.value.request + ' first. Repeat sends the same commit and never overwrites a branch.'
    return ''
})
</script>

<template>
    <!-- The row of the process says it for a step; a sending has no such row. -->
    <p v-if="stillRuns && cancelled && (!shown || shown.sent)" class="c2">
        Its process may still be running. Reel tries to stop it again when you cancel the run.
    </p>
    <p v-else-if="stillRuns && (!shown || shown.sent)" class="c2">
        Its process may still be running, so nothing new was started in the same files. Reel tries to stop it again when you press Repeat. If this comes
        back, restart your Mac.
    </p>
    <p v-if="loading && !shown" class="c2" role="status">Looking at what is known. This takes a few seconds.</p>
    <p v-if="failed" class="tone-fail" role="alert">{{ failed }}</p>
    <dl v-if="shown && !sent" class="pairs">
        <dt>Process</dt>
        <dd>{{ processes[shown.process || 'unknown'] }}</dd>
        <dt>Files</dt>
        <dd>{{ files[shown.files || 'unknown'] }}</dd>
    </dl>
    <dl v-else-if="sent" class="pairs">
        <dt>Branch</dt>
        <dd>
            <template v-if="sent.remote === 'ours' || sent.remote === 'other' || sent.remote === 'there'"><code>{{ sent.branch }}</code>{{ there(sent.remote) }}</template>
            <template v-else-if="sent.remote === 'none'"><code>{{ sent.branch }}</code>{{ off(sent.local) }}</template>
            <template v-else>
                {{ unsaid(sent.remote) }}
                <template v-if="here[sent.local]"> In your repository, <code>{{ sent.branch }}</code>{{ here[sent.local] }}</template>
            </template>
        </dd>
        <dt>{{ forge.Request }}</dt>
        <dd>
            <template v-if="stands"><a :href="sent.url" target="_blank" rel="noopener">{{ forge.sigil }}{{ sent.number }}</a> is {{ stands }}.</template>
            <template v-else-if="sent.pull === 'none'">None of this run.</template>
            <template v-else-if="sent.pull === 'unattributed'">The branch has one. Whether it is of this run is not known.</template>
            <template v-else>{{ unsaid(sent.pull) }}</template>
        </dd>
    </dl>
    <p v-if="hint" class="c2">{{ hint }}</p>
    <div class="actions stay">
        <button v-if="!cancelled" type="button" class="btn primary" :disabled="busy" @click="$emit('repeat')">Repeat</button>
        <CancelAsk :busy="busy" :primary="cancelled" @cancel="$emit('cancel', $event)" />
        <button v-if="asAgain" type="button" class="btn ghost" @click="load()">Ask again</button>
    </div>
</template>
