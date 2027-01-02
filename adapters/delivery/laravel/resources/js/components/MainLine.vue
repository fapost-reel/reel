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
/** Why Reel does not take the build by itself, or why the last press came to nothing. */
const why = computed(() => offer.value?.unfit || failed.value?.why || '')
const label = computed(() => {
    if (offer.value?.unfit) return 'Take it all the same'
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
                <p v-if="why" class="tone-fail">{{ failed && !failed.fell ? 'Did not start' : 'Did not work' }}</p>
                <p><button type="button" class="btn" :class="{ primary: managed.onMain && !why }" :disabled="busy || !!managed.phase" @click="move">{{ label }}</button></p>
            </template>
        </template>
        <template v-else>Nothing newer is built</template>
        <p v-if="managed.onMain">
            <button type="button" class="btn" :disabled="busy || !!managed.phase" @click="emit('press', '/reel/releases')">Back to releases</button>
        </p>
        <template #means>
            <p v-if="why">{{ why.charAt(0).toUpperCase() + why.slice(1).replace(/\.$/, '') }}.<template v-if="offer?.unfit"> Reel does not take it by itself any more.</template><template v-if="failed && !failed.fell"> What it said is in <code>builds/{{ failed.commit }}/start.log</code> in Reel’s data folder.</template></p>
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
            <p v-if="managed.oldParent">
                <b>What starts Reel on this Mac is older than this build,</b> and may not go back by itself. Run <code>reel login on</code> where Reel starts at login, then stop Reel and start it again.
            </p>
            <p>
                <b>If main starts and falls over later,</b> <template v-if="managed.oldParent">Reel may go back by itself only where main left the records as they were kept, and otherwise stops or tries the same build again</template><template v-else>Reel starts it once more, and the second time within an hour goes back to the build before. Your work is kept. Where
                main has changed how the records are kept, Reel puts the records back with the build before if nothing was done since; otherwise it tries the same build again and again</template>. Where this page does not open, stop Reel and type on this Mac, in Terminal:
            </p>
            <pre class="script-text"><code>{{ managed.back }}</code></pre>
            <p>
                It goes back to the build before and loses no work. Where main changed the records it puts them back as they were: a folder you connected since has to be connected again.
                It refuses where main has worked since. Then only this is left:
            </p>
            <pre class="script-text"><code>{{ managed.goBack }}</code></pre>
            <p>
                Keep both lines outside Reel<template v-if="!managed.onMain">; the press writes what they start</template>. The second brings back {{ number && !managed.onMain ? number : 'the release this Mac left' }}
                with its records as they were at the move: <b>all that Reel wrote since is lost to it,</b> set aside and not deleted. There every project waits for your yes, its autopilot is off and its unfinished runs are paused: look first at what main has sent since.
            </p>
            <p v-if="managed.onMain"><code>make main</code> in Reel’s own repository builds the newest commit whose checks passed. “Back to releases” switches nothing now: this build goes on, and the next release made after it is offered here.</p>
        </template>
    </SettingRow>
</template>
