<script setup lang="ts">
/** The row "Main" of "Reel itself", on the Mac Reel is developed on: there once `make main` has built a commit of main. */
import { computed } from 'vue'
import { moment } from '../format'
import { short, type Switching } from '../switching'
import SettingRow from './SettingRow.vue'

const props = defineProps<{
    managed: Switching
    /** The number of the release that runs, where it is one. */
    number?: string
    /** Something is under way, so that the press waits for it. */
    waits: boolean
    /** When that is over, as the button says it. */
    ends: string
    busy: boolean
    refusal: string
}>()
const emit = defineEmits<{ press: [path: string, body?: Record<string, unknown>] }>()

const offer = computed(() => props.managed.main)
const mine = computed(() => !!offer.value && props.managed.target === offer.value.commit)
const failed = computed(() => (props.managed.failed?.commit === offer.value?.commit ? props.managed.failed : null))
const label = computed(() => {
    if (failed.value) return 'Try again'
    const to = props.managed.onMain ? 'Switch to ' + short(offer.value!.commit) : 'Move to main'
    return props.waits ? to + ' ' + props.ends : to
})
const move = () => emit('press', '/reel/switch', { commit: offer.value!.commit, wait: props.waits, main: true })
</script>

<template>
    <SettingRow v-if="offer || managed.onMain" name="Main" :refusal="refusal">
        <template v-if="offer">
            <code>{{ short(offer.commit) }}</code>
            <p v-if="mine && managed.phase === 'waiting'">Waits for what is under way</p>
            <p v-else-if="mine && managed.phase === 'trying'">
                <button type="button" class="btn primary" disabled>Trying it on a copy of your records</button>
            </p>
            <p v-else-if="mine && managed.phase === 'stopping'">Switching</p>
            <template v-else-if="!offer.missing.length">
                <p v-if="failed" class="tone-fail">Did not start</p>
                <p><button type="button" class="btn" :class="{ primary: managed.onMain && !failed }" :disabled="busy || !!managed.phase" @click="move">{{ label }}</button></p>
            </template>
        </template>
        <template v-else>Nothing newer is built</template>
        <p v-if="managed.onMain">
            <button type="button" class="btn" :disabled="busy || !!managed.phase" @click="emit('press', '/reel/releases')">Back to releases</button>
        </p>
        <template #means>
            <p v-if="failed">{{ failed.why.charAt(0).toUpperCase() + failed.why.slice(1).replace(/\.$/, '') }}. What it said is in <code>builds/{{ failed.commit }}/start.log</code> in Reel’s data folder.</p>
            <template v-if="offer">
                <p v-if="offer.missing.length">It cannot be switched to: {{ offer.missing.join(', and ') }}.</p>
                <p v-else>
                    From main as it was on {{ moment(offer.at) }}. Its checks passed on GitHub<template v-if="offer.untested">; the tests on this Mac were not run</template>.
                    Reel tries it on a copy of your records first.<template v-if="waits"> Until the switch no new run starts, also not by the autopilot.</template>
                </p>
                <p v-if="!managed.onMain">
                    For the Mac Reel is developed on: Reel then runs main itself, on the same projects and records.
                    The records and the release that runs are copied to <code>before-main/</code> in Reel’s data folder first.
                </p>
            </template>
            <p>
                <b>If main starts and breaks later,</b> Reel does not take an earlier build by itself, and this page may not open. Then type on this Mac, in Terminal:
            </p>
            <pre class="script-text"><code>{{ managed.goBack }}</code></pre>
            <p>
                Keep that line outside Reel<template v-if="!managed.onMain">; the press writes the script</template>. It brings back {{ number && !managed.onMain ? number : 'the release this Mac left' }}
                with its records as they were at the move and starts it. There every project waits for your yes, its autopilot is off and its unfinished runs are paused: look first at what main has sent since. What Reel wrote since is set aside, not deleted.
            </p>
            <p v-if="managed.onMain"><code>make main</code> in Reel’s own repository builds the newest commit whose checks passed. “Back to releases” switches nothing now: this build goes on, and the next release made after it is offered here.</p>
        </template>
    </SettingRow>
</template>
