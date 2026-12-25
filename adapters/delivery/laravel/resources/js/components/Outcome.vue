<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ask } from '../actions'
import { useForge } from '../forge'
import type { Held, Outcome } from '../types'

/** What is known of an attempt nobody knows the end of, and the ways on. */
// cancelled: the run was asked to be cancelled, and Reel refuses a repeat of such a run.
const props = defineProps<{ address: string; busy: boolean; cancelled: boolean; stillRuns?: boolean }>()
defineEmits<{ repeat: []; close: [] }>()

const shown = ref<Outcome>()
const failed = ref('')
const loading = ref(false)
const forge = useForge()

// Reel asks the sandbox, git and the forge for it, so it is a request of its own. The buttons do not wait.
async function load() {
    if (loading.value) return
    loading.value = true
    failed.value = ''
    shown.value = undefined
    try {
        const got = await ask<Outcome>(props.address + '/outcome')
        if (got.error) failed.value = got.error
        else shown.value = got
    } catch {
        failed.value = 'What is known could not be read. Check that Reel runs, then ask again.'
    }
    loading.value = false
}
onMounted(load)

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
})[held]

const pulls = { open: 'open', merged: 'merged', closed: 'closed' } as const
const stands = computed(() => (sent.value && sent.value.pull in pulls ? pulls[sent.value.pull as keyof typeof pulls] : ''))

const asAgain = computed(() => {
    const s = shown.value
    return !!failed.value || s?.files === 'unknown' || s?.process === 'unknown' || s?.sent?.remote === 'unknown' || s?.sent?.pull === 'unknown'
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
    return s.remote === 'other' || s.local === 'other' ? 'Repeat never overwrites that branch.' : ''
})
</script>

<template>
    <!-- The row of the process says it for a step; a sending has no such row. -->
    <p v-if="stillRuns && !cancelled && (!shown || shown.sent)" class="c2">
        Its process may still be running, so nothing new was started in the same files. Reel tries to stop it again when you press Repeat. If this comes
        back, restart your Mac.
    </p>
    <p v-if="loading" class="c2" role="status">Looking at what is known. This takes a few seconds.</p>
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
                {{ sent.remote === 'no_forge' ? noForge : silent }}
                <template v-if="here[sent.local]"> In your repository, <code>{{ sent.branch }}</code>{{ here[sent.local] }}</template>
            </template>
        </dd>
        <dt>{{ forge.Request }}</dt>
        <dd>
            <template v-if="stands"><a :href="sent.url" target="_blank" rel="noopener">#{{ sent.number }}</a> is {{ stands }}.</template>
            <template v-else-if="sent.pull === 'none'">None of this run.</template>
            <template v-else-if="sent.pull === 'unattributed'">The branch has one. Whether it is of this run is not known.</template>
            <template v-else>{{ sent.pull === 'no_forge' ? noForge : silent }}</template>
        </dd>
    </dl>
    <p v-if="hint" class="c2">{{ hint }}</p>
    <div class="actions stay">
        <button v-if="cancelled" type="button" class="btn primary" :disabled="busy" @click="$emit('close')">Close the run</button>
        <template v-else>
            <button type="button" class="btn primary" :disabled="busy" @click="$emit('repeat')">Repeat</button>
            <button type="button" class="btn" :disabled="busy" @click="$emit('close')">Close</button>
        </template>
        <button v-if="asAgain" type="button" class="btn ghost" @click="load">Ask again</button>
    </div>
</template>
